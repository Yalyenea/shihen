package remote

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"shihen/internal/domain"
)

// Vault keeps the sharing key and received links out of preferences and backups.
type Vault interface {
	Get(string) ([]byte, error)
	Set(string, []byte) error
	Delete(string) error
}

type Device struct {
	Alert   bool   `json:"alert,omitempty"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Direct  bool   `json:"direct,omitempty"`
	Paused  bool   `json:"paused,omitempty"`
}

func (d Device) HostLabel() string {
	if _, host, ok := strings.Cut(d.Address, "@"); ok {
		return host
	}
	return d.Address
}

type config struct {
	Devices []Device `json:"devices,omitempty"`
	Share   string   `json:"share,omitempty"`
}

type Monitor struct {
	usage            UsageReader
	onLoad           loadHandler
	sharingUsage     bool
	ctx              context.Context
	path             string
	vault            Vault
	latest           latestFunc
	info             DeviceInfo
	phone            *phoneState
	sensors          temperatureSource
	temperatureViews atomic.Int32

	edit              sync.Mutex // serialize writes and vault operations without blocking the UI
	mu                sync.Mutex
	cfg               config
	loadErr, shareErr error
	server            *http.Server
	cancelRestore     context.CancelFunc
	link              string
	watching          bool
	paused            bool
	previews          map[*preview]bool
	idle              *time.Timer
	changes           chan struct{}
	refresh           domain.RefreshSeconds
	active            map[string]*connection
	usageViews        map[string]int
	total             []domain.SystemPoint
	members           []sourceStamp
	wg                sync.WaitGroup
}

type connection struct {
	ctx         context.Context
	invitation  *invitation
	cpu, memory streak
	cancel      context.CancelFunc
	boot, os    string
	info        DeviceInfo
	points      []domain.SystemPoint
	err         error
}

const shareKey = "remote:share"

func New(ctx context.Context, path string, vault Vault, latest latestFunc) *Monitor {
	return newMonitor(ctx, path, vault, latest, nil)
}

func newMonitor(ctx context.Context, path string, vault Vault, latest latestFunc, phone *phoneState) *Monitor {
	m := &Monitor{phone: phone, paused: phone != nil, changes: make(chan struct{}, 1), ctx: ctx, path: path, vault: vault, latest: latest, active: make(map[string]*connection)}
	data, err := os.ReadFile(path)
	if err == nil {
		var cfg config
		if json.Unmarshal(data, &cfg) != nil || !cfg.valid() {
			m.loadErr = ErrConfig
		} else {
			m.cfg = cfg
		}
	} else if !errors.Is(err, os.ErrNotExist) || path == "" {
		m.loadErr = ErrConfig
	}
	if m.cfg.Share != "" && phone == nil {
		m.startRestoreLocked()
	}
	context.AfterFunc(ctx, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.idle != nil {
			m.idle.Stop()
			m.idle = nil
		}
		if m.server != nil {
			m.server.Close()
		}
	})
	return m
}

func (cfg config) valid() bool {
	if cfg.Share != "" && !privateAddress(cfg.Share) {
		return false
	}
	seen := map[string]bool{}
	for _, d := range cfg.Devices {
		if seen[d.ID] || len(d.ID) < 26 || len(d.ID) > 64 || !sshName.MatchString(d.ID) || d.Name == "" || !validName(d.Name) {
			return false
		}
		seen[d.ID] = true
		if d.Direct {
			if !privateAddress(d.Address) {
				return false
			}
		} else if _, err := sshArgs(d.Address, 0); err != nil {
			return false
		}
	}
	return len(cfg.Devices) <= 32
}

func validName(name string) bool {
	return utf8.RuneCountInString(name) <= 60 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (m *Monitor) Devices() []Device { return m.config().Devices }

func (m *Monitor) config() config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return config{Devices: slices.Clone(m.cfg.Devices), Share: m.cfg.Share}
}

// A device keeps its ID across edits, including changes to its endpoint.
// Only the affected stream needs to restart after the edit succeeds.
type endpointEdit struct {
	id        string
	wasDirect bool
	link      string
}

func (m *Monitor) save(cfg config, edit endpointEdit) error {
	if m.loadErr != nil || m.ctx.Err() != nil || !cfg.valid() {
		return ErrConfig
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	tmp := m.path + ".tmp"
	if err != nil || os.MkdirAll(filepath.Dir(m.path), 0700) != nil || os.WriteFile(tmp, data, 0600) != nil {
		return ErrConfig
	}
	// Stage the file first. If the vault is locked, the device stays editable
	// and a failed removal can be retried without losing the old link.
	defer os.Remove(tmp)
	key := "remote:" + edit.id
	var previous []byte
	if edit.wasDirect {
		previous, err = m.vault.Get(key)
		if err != nil {
			return ErrVault
		}
	}
	if edit.link != "" {
		err = m.vault.Set(key, []byte(edit.link))
	} else if edit.wasDirect {
		err = m.vault.Delete(key)
	}
	if err != nil {
		return ErrVault
	}
	if os.Rename(tmp, m.path) != nil {
		if len(previous) > 0 {
			err = m.vault.Set(key, previous)
		} else if edit.link != "" {
			err = m.vault.Delete(key)
		}
		if err != nil {
			return ErrVault
		}
		return ErrConfig
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = cfg
	m.disconnectLocked(edit.id)
	m.syncLocked()
	m.notify()
	return nil
}

func (m *Monitor) Save(d Device, link string) error {
	m.edit.Lock()
	defer m.edit.Unlock()
	cfg := m.config()
	index := slices.IndexFunc(cfg.Devices, func(old Device) bool { return d.ID == old.ID })
	if d.ID != "" && index < 0 {
		return ErrConfig
	}
	d.Address = strings.TrimSpace(d.Address)
	d.Name = strings.TrimSpace(d.Name)
	link = strings.TrimSpace(link)
	if d.Direct {
		if link != "" {
			inv, err := parseLink(link)
			if err != nil {
				return err
			}
			d.Address = inv.address
			if d.Address == cfg.Share {
				return ErrDuplicate
			}
		} else if index < 0 || !cfg.Devices[index].Direct || d.Address != cfg.Devices[index].Address {
			return ErrPair
		}
	} else if _, err := sshArgs(d.Address, 0); err != nil || link != "" {
		return ErrAddress
	}
	if d.Name == "" || index >= 0 && d.Name == cfg.Devices[index].Name && d.Name == cfg.Devices[index].HostLabel() {
		d.Name = d.HostLabel()
	}
	if !validName(d.Name) {
		return ErrAddress
	}
	for _, old := range cfg.Devices {
		if old.ID != d.ID && (strings.EqualFold(old.Name, d.Name) || old.Direct == d.Direct && strings.EqualFold(old.Address, d.Address)) {
			return ErrDuplicate
		}
	}
	var edit endpointEdit
	if index < 0 {
		if len(cfg.Devices) >= 32 {
			return ErrConfig
		}
		d.ID = rand.Text()
		cfg.Devices = append(cfg.Devices, d)
		if link != "" {
			edit = endpointEdit{id: d.ID, link: link}
		}
	} else {
		old := cfg.Devices[index]
		if old.Direct != d.Direct || old.Address != d.Address || link != "" {
			edit = endpointEdit{id: d.ID, wasDirect: old.Direct, link: link}
		} else if old.Alert != d.Alert || old.Name != d.Name {
			edit.id = d.ID
		}
		cfg.Devices[index] = d
	}
	return m.save(cfg, edit)
}

func (m *Monitor) Remove(id string) error {
	m.edit.Lock()
	defer m.edit.Unlock()
	cfg := m.config()
	i := slices.IndexFunc(cfg.Devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		return ErrConfig
	}
	d := cfg.Devices[i]
	cfg.Devices = slices.Delete(cfg.Devices, i, i+1)
	return m.save(cfg, endpointEdit{id: d.ID, wasDirect: d.Direct})
}

// The tunnel may appear after login. A phone only retries during the
// current foreground session, even if several resumes occur within 15s.
func (m *Monitor) startRestoreLocked() {
	if m.cancelRestore != nil {
		m.cancelRestore()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelRestore = cancel
	go func() {
		defer cancel()
		for ctx.Err() == nil && m.retryShare(ctx) == ErrBind {
			select {
			case <-ctx.Done():
				return
			case <-time.After(15 * time.Second):
			}
		}
	}()
}

func (m *Monitor) RetryShare() error {
	return m.retryShare(m.ctx)
}

func (m *Monitor) retryShare(ctx context.Context) error {
	m.edit.Lock()
	defer m.edit.Unlock()
	m.mu.Lock()
	address, running := m.cfg.Share, m.server != nil || m.phone != nil && m.paused
	m.mu.Unlock()
	if ctx.Err() != nil || address == "" || running {
		return nil
	}
	data, err := m.vault.Get(shareKey)
	var id identity
	if err != nil || json.Unmarshal(data, &id) != nil || len(id.Seed) != 32 {
		err = ErrVault
	} else {
		_, err = parseLink(id.link(address))
		if err == nil {
			err = m.listen(ctx, address, id)
		}
	}
	m.mu.Lock()
	if ctx.Err() != nil || m.phone != nil && m.paused {
		m.mu.Unlock()
		return context.Canceled
	}
	if err == nil || m.shareErr != err {
		m.shareErr = err
		m.notify()
	}
	m.mu.Unlock()
	return err
}

func (m *Monitor) listen(ctx context.Context, address string, id identity) error {
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", net.JoinHostPort(address, sharePort))
	if err != nil {
		return ErrBind
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.phone != nil && m.paused {
		l.Close()
		return context.Canceled
	}
	m.sharingUsage = id.IncludeUsage
	m.server = serve(l, id, m.latest, m.infoForShare, m.sharedUsage)
	m.link = id.link(address)
	m.shareErr = nil
	return nil
}

func (m *Monitor) Link() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.link
}

// Stopping sharing revokes every outstanding invitation, including on restart.
func (m *Monitor) Share(address string) error { return m.ShareWithUsage(address, false) }
func (m *Monitor) ShareWithUsage(address string, details bool) error {
	m.edit.Lock()
	defer m.edit.Unlock()
	cfg := m.config()
	if address == "" {
		// Stop the listener even if persistence has become unavailable.
		m.stopSharing()
		cfg.Share = ""
		err := m.save(cfg, endpointEdit{})
		vaultErr := m.vault.Delete(shareKey)
		if err != nil {
			return err
		}
		if vaultErr != nil {
			return ErrVault
		}
		return nil
	}
	m.mu.Lock()
	loadErr := m.loadErr
	m.mu.Unlock()
	if loadErr != nil {
		return loadErr
	}
	if cfg.Share != "" || !slices.ContainsFunc(m.Addresses(), func(a Address) bool { return a.IP == address }) {
		return ErrBind
	}
	id, err := newIdentity(address)
	if err != nil {
		return ErrVault
	}
	id.IncludeUsage = details && m.phone == nil
	data, err := json.Marshal(id)
	if err != nil || m.vault.Set(shareKey, data) != nil {
		return ErrVault
	}
	cfg.Share = address
	if err = m.listen(m.ctx, address, id); err == nil {
		if err = m.save(cfg, endpointEdit{}); err == nil {
			return nil
		}
		m.stopSharing()
	}
	_ = m.vault.Delete(shareKey)
	return err
}

func (m *Monitor) stopSharing() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopSharingLocked()
}

func (m *Monitor) stopSharingLocked() {
	if m.cancelRestore != nil {
		m.cancelRestore()
		m.cancelRestore = nil
	}
	if m.server != nil {
		m.server.Close()
	}
	m.server, m.link, m.shareErr = nil, "", nil
	m.notify()
}

// The first reading and availability changes shouldn't wait on the local
// dashboard's tick. Regular samples keep using that shared rendering cadence.
func (m *Monitor) Changes() <-chan struct{} { return m.changes }

func (m *Monitor) notify() {
	select {
	case m.changes <- struct{}{}:
	default:
	}
}

type preview struct{ hidden []string }

// Preview keeps connections shared while the quick view is open. Closing the
// popover releases its interest without disturbing the main window.
func (m *Monitor) Preview(refresh domain.RefreshSeconds, hidden []string) func() {
	m.mu.Lock()
	m.setRefreshLocked(refresh)
	if m.previews == nil {
		m.previews = make(map[*preview]bool)
	}
	request := &preview{hidden: hidden}
	m.previews[request] = !slices.Contains(hidden, TotalID)
	m.syncLocked()
	m.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			delete(m.previews, request)
			m.releaseLocked()
		})
	}
}

func (m *Monitor) Watch(on bool, refresh domain.RefreshSeconds) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !on && m.watching {
		m.watching = false
		if m.phone != nil || runtime.GOOS == "ios" {
			m.syncLocked()
		} else {
			m.releaseLocked()
		}
		return
	}
	m.watching = on
	if on {
		m.setRefreshLocked(refresh)
	}
	m.syncLocked()
}

func (m *Monitor) setRefreshLocked(refresh domain.RefreshSeconds) {
	if m.refresh.Seconds() != refresh.Seconds() {
		m.stopLocked()
	}
	m.refresh = refresh
}

// Desktops keep explicitly enabled shares live. Phones release the listener
// as well as outbound connections whenever the app leaves the foreground.
func (m *Monitor) Pause(paused bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.paused == paused {
		return
	}
	m.paused = paused
	if paused && m.phone != nil {
		m.stopSharingLocked()
		*m.phone = phoneState{}
		m.info = DeviceInfo{}
	}
	if !paused && (m.phone != nil || m.shareErr == ErrVault) && m.cfg.Share != "" && m.server == nil {
		m.startRestoreLocked()
	}
	if paused && m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	m.syncLocked()
	m.notify()
}

func (m *Monitor) stopLocked() {
	for _, c := range m.active {
		c.cancel()
	}
	clear(m.active)
	m.total = nil
}

func (m *Monitor) subscribedLocked() bool {
	return m.watching || len(m.previews) > 0 || m.backgroundLocked()
}

// Briefly retain the same streams while moving between the popover, main
// dashboard and settings. An explicit pause or removal always wins.
func (m *Monitor) releaseLocked() {
	if m.subscribedLocked() {
		m.syncLocked()
		return
	}
	if len(m.active) == 0 || m.ctx.Err() != nil {
		return
	}
	if m.idle != nil {
		m.idle.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(4*time.Second, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.idle != timer {
			return
		}
		m.idle = nil
		m.syncLocked()
	})
	m.idle = timer
}

func (m *Monitor) syncLocked() {
	active := m.subscribedLocked()
	if active && m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	if m.paused || m.ctx.Err() != nil || (!active && m.idle == nil) {
		m.stopLocked()
		return
	}
	wanted := func(d Device) bool {
		if d.Paused {
			return false
		}
		if m.watching || d.Alert && m.onLoad != nil {
			return true
		}
		for request, total := range m.previews {
			if total || !slices.Contains(request.hidden, d.ID) {
				return true
			}
		}
		// The grace period only retains already open streams.
		return m.idle != nil && m.active[d.ID] != nil
	}
	for id := range m.active {
		if !slices.ContainsFunc(m.cfg.Devices, func(d Device) bool { return d.ID == id && wanted(d) }) {
			m.disconnectLocked(id)
		}
	}
	for _, d := range m.cfg.Devices {
		if !wanted(d) || m.active[d.ID] != nil {
			continue
		}
		ctx, cancel := context.WithCancel(m.ctx)
		c := &connection{ctx: ctx, cancel: cancel}
		m.active[d.ID] = c
		refresh := m.refresh
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			m.run(ctx, d, c, refresh)
		}()
	}
}

// Wait blocks until active remote stream workers exit or ctx expires.
func (m *Monitor) Wait(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (m *Monitor) disconnectLocked(id string) {
	if c := m.active[id]; c != nil {
		c.cancel()
		delete(m.active, id)
		m.total = nil
	}
}

func (m *Monitor) Retry(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.disconnectLocked(id)
	m.syncLocked()
	m.notify()
}

func (m *Monitor) run(ctx context.Context, d Device, c *connection, refresh domain.RefreshSeconds) {
	local := bootID()
	wait := 3 * time.Second
	receive := func(v sample) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if v.Boot != "" && strings.EqualFold(v.Boot, local) {
			return ErrDuplicate
		}
		now := time.Now()
		if len(c.points) > 0 && (c.err != nil || !strings.EqualFold(c.boot, v.Boot)) {
			c.points, m.total = nil, nil
			c.cpu.reset()
			c.memory.reset()
		}
		if len(c.points) == 0 || runtime.GOOS == "ios" {
			m.notify()
		}
		c.err = nil
		c.boot, c.os, c.info = strings.ToLower(v.Boot), v.OS, v.Info
		point := v.point(now, refresh)
		c.points = appendPoint(c.points, point)
		m.checkLoadLocked(c, d, point, now)
		wait = 3 * time.Second
		return nil
	}
	temperatures := func() bool { return m.temperatureViews.Load() > 0 }
	backoff := time.Minute
	stream := func() error { return sshStream(ctx, d.Address, refresh, receive, temperatures) }
	if d.Direct {
		// A phone stops its listener when the app isn't on screen.
		backoff = 10 * time.Second
		m.edit.Lock()
		if ctx.Err() != nil {
			m.edit.Unlock()
			return
		}
		data, err := m.vault.Get("remote:" + d.ID)
		m.edit.Unlock()
		if ctx.Err() != nil {
			return
		}
		inv, parseErr := parseLink(string(data))
		if err != nil || parseErr != nil || inv.address != d.Address {
			m.mu.Lock()
			c.err = ErrPair
			if err != nil {
				c.err = ErrVault
			}
			m.notify()
			m.mu.Unlock()
			return
		}
		m.mu.Lock()
		c.invitation = &inv
		m.mu.Unlock()
		stream = func() error {
			return inv.stream(ctx, refresh, receive, temperatures)
		}
	}
	for ctx.Err() == nil {
		err := stream()
		if ctx.Err() != nil {
			return
		}
		m.mu.Lock()
		if c.err != err {
			m.notify()
		}
		// A disconnected peer can no longer confirm the load or its cause.
		c.cpu.reset()
		c.memory.reset()
		c.err = err
		m.mu.Unlock()
		switch err {
		case ErrPair, ErrDuplicate, ErrTrust, ErrAuth, ErrSSH, ErrAddress:
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, backoff)
	}
}
