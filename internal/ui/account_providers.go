package ui

import (
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type accountProvider struct {
	id, env, name string
	region, group string
	help          func() string
}

// Regional credentials are independent. Selecting a different site must also
// change the destination and the suggested environment variable.
func accountProviders() []accountProvider {
	sub, api, team := locales.AcctSubscriptions(), locales.AcctProviders(), locales.AcctOrganizations()
	cn, intl := locales.AcctRegionCN(), locales.AcctRegionIntl()
	return []accountProvider{
		{domain.ProviderOpenCodeGo, "OPENCODE_GO_API_KEY", "OpenCode Go", "", sub, locales.AcctOpencode},
		{domain.ProviderCommandCode, "COMMAND_CODE_API_KEY", "Command Code", "", sub, locales.AcctCommand},
		{domain.ProviderKimi, "KIMI_CODE_API_KEY", "Kimi Code", cn, sub, locales.AcctKimi},
		{domain.ProviderKimiIntl, "KIMI_CODE_INTL_API_KEY", "Kimi Code", intl, sub, locales.AcctKimi},
		{domain.ProviderMiniMaxCN, "MINIMAX_CN_CODING_API_KEY", "MiniMax", cn, sub, locales.AcctMinimax},
		{domain.ProviderMiniMax, "MINIMAX_CODING_API_KEY", "MiniMax", intl, sub, locales.AcctMinimax},
		{domain.ProviderGLM, "BIGMODEL_API_KEY", "GLM Coding Plan", "", sub, locales.AcctGlm},
		{domain.ProviderZAI, "Z_AI_API_KEY", "Z.ai Coding Plan", "", sub, locales.AcctGlm},
		{domain.ProviderDeepSeek, "DEEPSEEK_API_KEY", "DeepSeek", "", api, locales.AcctBalance},
		{domain.ProviderOpenAI, "OPENAI_ADMIN_KEY", "OpenAI", "", api, locales.AcctOpenAIHelp},
		{domain.ProviderOpenCodeZen, "OPENCODE_ZEN_API_KEY", "OpenCode Zen", "", api, locales.AcctZen},
		{domain.ProviderOpenRouter, "OPENROUTER_API_KEY", "OpenRouter", "", api, locales.AcctRouter},
		{domain.ProviderMoonshot, "MOONSHOT_API_KEY", "Moonshot", cn, api, locales.AcctBalance},
		{domain.ProviderMoonshotIntl, "MOONSHOT_INTL_API_KEY", "Moonshot", intl, api, locales.AcctBalance},
		{domain.ProviderCustom, "", locales.AcctCustomName(), "", api, locales.AcctCustom},
		{domain.ProviderCopilot, "GITHUB_COPILOT_TOKEN", "GitHub Copilot", "", team, locales.AcctGithub},
		{domain.ProviderAnthropic, "ANTHROPIC_ADMIN_KEY", "Anthropic", "", team, locales.AcctAnthropic},
		{domain.ProviderCursor, "CURSOR_ADMIN_KEY", "Cursor", "", team, locales.AcctCursor},
		{domain.ProviderDevin, "DEVIN_API_KEY", "Devin", "", team, locales.AcctDevin},
		{domain.ProviderBailian, "DASHSCOPE_API_KEY", locales.AcctBailianName(), "", team, locales.AcctBailian},
	}
}

func accountService(id string) accountProvider {
	for _, p := range accountProviders() {
		if p.id == id {
			return p
		}
	}
	return accountProvider{id: id, name: id, help: locales.AccountInvalidError}
}

func accountProviderName(id string) string {
	p := accountService(id)
	if p.region != "" {
		return p.name + " · " + p.region
	}
	return p.name
}

func servicePicker(current *ui.Signal[string], choose func(accountProvider)) {
	query := ui.NewSignal("")
	size := ui.Current().Size()
	currentName := ui.NewMemo(func() string { return accountService(current.Get()).name })
	searchText := func(value string) string { return strings.Join(strings.Fields(strings.ToLower(value)), "") }
	ui.SearchField(query).Placeholder(locales.AcctSearch()).Label(locales.AcctSearch()).Style(s.Width(s.Fill), s.Height(26), s.MinHeight(26), s.FontSize(12), s.Padding(4, 24, 4, 28), s.Radius(8), s.BorderWidth(0), s.Background(colHover), s.Focused(s.Background(colActiveBg)))
	ui.Dynamic(func() {
		q := searchText(query.Get())
		ui.ScrollView().Scrollbars(false).Style(s.Width(s.Fill), s.Dynamic(func() s.Attr { return s.Height(max(210, min(440, size.Get().Height-275))) })).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 6, 0, 0), s.Gap(2)).Children(func() {
				var group, prev string
				for _, p := range accountProviders() {
					if p.name == prev || !strings.Contains(searchText(p.name+"|"+p.id+"|"+p.env+"|"+p.group), q) {
						continue
					}
					prev = p.name
					if group != p.group {
						group = p.group
						ui.Text(group).Style(stMicroLabel, s.Padding(10, 9, 5, 9))
					}
					ui.Text(p.name).Style(stRangeTab, s.FontSize(13), s.Padding(7, 10), s.Width(s.Fill), s.When(func() bool { return currentName.Get() == p.name }, stTopTabActive)).Label(p.name).OnClick(func() {
						if accountService(current.Peek()).name == p.name {
							choose(accountService(current.Peek()))
							return
						}
						choose(p)
					})
				}
				if group == "" {
					ui.Text(locales.AcctNoMatch()).Style(stMuted, s.Padding(12, 8), s.Width(s.Fill))
				}
			})
		})
	})
}
