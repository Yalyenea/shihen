package ui

import (
	"context"
	"runtime"
	"testing"
	"time"

	"shihen/internal/domain"

	"github.com/egoist/mygo/ui"
)

type settingsOperation struct {
	action  string
	account domain.APIAccount
	key     string
}

type settingsManager chan settingsOperation

func (m settingsManager) Add(_ context.Context, a domain.APIAccount, key string) error {
	m <- settingsOperation{"add", a, key}
	return nil
}
func (m settingsManager) Update(_ context.Context, a domain.APIAccount, key string) error {
	m <- settingsOperation{"update", a, key}
	return nil
}
func (m settingsManager) Test(_ context.Context, a domain.APIAccount, key string) error {
	m <- settingsOperation{"test", a, key}
	return nil
}
func (m settingsManager) SetEnabled(_ context.Context, id string, enabled bool) error {
	m <- settingsOperation{action: "toggle", account: domain.APIAccount{ID: id, Enabled: enabled}}
	return nil
}
func (m settingsManager) Refresh(_ context.Context, id string) error {
	m <- settingsOperation{action: "refresh", account: domain.APIAccount{ID: id}}
	return nil
}
func (m settingsManager) Delete(_ context.Context, id string) error {
	m <- settingsOperation{action: "delete", account: domain.APIAccount{ID: id}}
	return nil
}

func TestAPIAccountSettings(t *testing.T) {
	ops := make(settingsManager, 8)
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	d.initial.Accounts = []domain.AccountView{{APIAccount: domain.APIAccount{ID: "a", Name: "Work", Provider: "deepseek", EnvVar: "DEEPSEEK_API_KEY", Enabled: true}}}
	tt := ui.NewTester(RootWithHost(d, HostActions{Accounts: ops, AIAgents: []string{"pi", "omp", "opencode"}}), 1120, 1660)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	next := func(action string) settingsOperation {
		t.Helper()
		select {
		case op := <-ops:
			if op.action != action {
				t.Fatalf("got %s, want %s", op.action, action)
			}
			return op
		case <-time.After(time.Second):
			t.Fatal("missing operation", action)
			return settingsOperation{}
		}
	}
	click("设置")
	click("AI 账户")
	waitForText(t, tt, "Work")
	click("立即刷新 · Work")
	if next("refresh").account.ID != "a" {
		t.Fatal("wrong account")
	}
	click("添加账户")
	click("DeepSeek")
	click("账户名称（可选）")
	tt.Type("Home")
	click("测试连接")
	waitForText(t, tt, "连接成功")
	if op := next("test"); op.key != "" || op.account.EnvVar != "DEEPSEEK_API_KEY" || op.account.Name != "Home" {
		t.Fatal("invalid env configuration", op.account)
	}
	click("OpenAI")
	click("项目 ID（可选）")
	tt.Type("proj_1")
	click("系统凭据库")
	if runtime.GOOS == "linux" && (!tt.HasText("libsecret") || !tt.HasText("Secret Service")) || runtime.GOOS == "windows" && !tt.HasText("Windows 凭据管理器") {
		t.Fatal(tt.Texts())
	}
	click("API Key")
	tt.Type("test-only-secret")
	if tt.HasText("test-only-secret") {
		t.Fatal("password visible")
	}
	click("OpenRouter")
	click("测试连接")
	waitForText(t, tt, "请输入 API Key")
	click("环境变量")
	click("变量名")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("CUSTOM_OPENROUTER_KEY")
	click("保存账户")
	waitForText(t, tt, "已保存")
	if op := next("add"); op.key != "" || op.account.EnvVar != "CUSTOM_OPENROUTER_KEY" || op.account.Enabled || op.account.ProjectID != "" {
		t.Fatal("credential crossed providers", op.account)
	}
	click("添加账户")
	click("账户名称（可选）")
	tt.Type("Dev")
	click("OpenAI")
	click("项目 ID（可选）")
	tt.Type("proj_2")
	click("系统凭据库")
	click("API Key")
	tt.Type("fixture")
	click("保存账户")
	waitForText(t, tt, "已保存")
	if op := next("add"); op.key != "fixture" || op.account.EnvVar != "" || op.account.Enabled || op.account.ProjectID != "proj_2" {
		t.Fatal("invalid keyring configuration", op.account)
	}
	click("自动同步 · Work")
	if op := next("toggle"); op.account.ID != "a" || op.account.Enabled {
		t.Fatal("wrong toggle")
	}
	for deadline := time.Now().Add(time.Second); tt.HasText("正在处理") && time.Now().Before(deadline); {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	click("编辑 · Work")
	click("关联本机工具")
	click("Pi")
	click("Oh My Pi")
	click("保存更改")
	waitForText(t, tt, "更改已保存")
	if op := next("update"); op.key != "" || op.account.ID != "a" || op.account.LocalAgents != "pi omp" {
		t.Fatal("agent links", op.account)
	}
	click("编辑 · Work")
	click("变量名")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("REPLACEMENT_KEY")
	click("保存更改")
	click("取消")
	if len(ops) != 0 {
		t.Fatal("changed credentials without confirmation")
	}
	click("保存更改")
	click("清除旧账单并保存")
	waitForText(t, tt, "已保存")
	if op := next("update"); op.account.EnvVar != "REPLACEMENT_KEY" {
		t.Fatal(op.account)
	}
	click("编辑 · Work")
	click("删除 · Work")
	click("取消")
	click("删除 · Work")
	click("删除账户")
	if next("delete").account.ID != "a" {
		t.Fatal("wrong account")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
}

func TestAccountPickerAndLinks(t *testing.T) {
	ops := make(settingsManager, 4)
	d := newFakeDashboard()
	d.initial = sampleSnapshot(time.Now().UnixMilli())
	d.initial.Accounts = []domain.AccountView{{APIAccount: domain.APIAccount{ID: "go", Name: "Studio", Provider: domain.ProviderOpenCodeGo, LocalAgents: "pi"}}}
	tt := ui.NewTester(RootWithHost(d, HostActions{Accounts: ops, AIAgents: []string{"pi", "opencode"}}), 560, 780)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	click("AI")
	click("账户")
	click("Pi")
	waitForText(t, tt, "关联账户")
	click("Studio")
	click("管理账户")
	click("添加账户")
	click("搜索服务商")
	tt.Type("kimi")
	click("Kimi Code")
	click("系统凭据库")
	click("API Key")
	tt.Type("test-credential")
	click("国际站")
	click("测试连接")
	waitForText(t, tt, "请输入 API Key")
	click("环境变量")
	click("测试连接")
	waitForText(t, tt, "连接成功")
	if op := <-ops; op.action != "test" || op.account.Provider != domain.ProviderKimiIntl || op.account.EnvVar != "KIMI_CODE_INTL_API_KEY" || op.key != "" {
		t.Fatal(op.account)
	}
	click("更换服务")
	click("搜索服务商")
	tt.Type("commandcode")
	click("Command Code")
	click("保存账户")
	waitForText(t, tt, "已保存")
	if op := <-ops; op.action != "add" || op.account.Provider != domain.ProviderCommandCode || op.account.Name != "Command Code" || op.account.EnvVar != "COMMAND_CODE_API_KEY" || op.account.Enabled || op.key != "" {
		t.Fatal(op.account)
	}
	tt.Resize(960, 740)
	tt.Frame()
	click("添加账户")
	click("保存账户")
	waitForText(t, tt, "已保存")
	if op := <-ops; op.action != "add" || op.account.Provider != domain.ProviderOpenCodeGo || op.account.EnvVar != "OPENCODE_GO_API_KEY" {
		t.Fatal(op.account)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
}
