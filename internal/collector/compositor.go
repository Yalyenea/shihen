package collector

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"time"

	"shihen/internal/domain"
)

type swayNode struct {
	PID      int
	Focused  bool
	AppID    string                 `json:"app_id"`
	Window   struct{ Class string } `json:"window_properties"`
	Nodes    []swayNode
	Floating []swayNode `json:"floating_nodes"`
}

func (n *swayNode) focused() *swayNode {
	if n.Focused {
		return n
	}
	for _, children := range [][]swayNode{n.Nodes, n.Floating} {
		for i := range children {
			if f := children[i].focused(); f != nil {
				return f
			}
		}
	}
	return nil
}

func queryWindow(c io.ReadWriter, sway bool, resourceID func(int) string) (domain.Foreground, error) {
	var f domain.Foreground
	var err error
	var pid int
	if sway {
		var header [14]byte
		copy(header[:], "i3-ipc")
		binary.NativeEndian.PutUint32(header[10:], 4)
		if _, err = c.Write(header[:]); err != nil {
			return f, err
		}
		if _, err = io.ReadFull(c, header[:]); err != nil {
			return f, err
		}
		size := binary.NativeEndian.Uint32(header[6:])
		if string(header[:6]) != "i3-ipc" || binary.NativeEndian.Uint32(header[10:]) != 4 || size > 16<<20 {
			return f, errors.New("invalid sway reply")
		}
		var tree swayNode
		if err = json.NewDecoder(io.LimitReader(c, int64(size))).Decode(&tree); err != nil {
			return f, err
		}
		if w := tree.focused(); w != nil {
			pid = w.PID
			f.AppID = w.AppID
			if f.AppID == "" {
				f.AppID = w.Window.Class
			}
		}
	} else {
		if _, err = io.WriteString(c, "j/activewindow"); err != nil {
			return f, err
		}
		var w struct {
			Class string
			PID   int
		}
		if err = json.NewDecoder(io.LimitReader(c, 1<<20)).Decode(&w); err != nil {
			return f, err
		}
		pid = w.PID
		f.AppID = w.Class
	}
	if pid > 0 && f.AppID != "" {
		f.ResourceID = resourceID(pid)
	}
	f.Name = f.AppID
	f.ObservedAt = time.Now()
	return f, nil
}
