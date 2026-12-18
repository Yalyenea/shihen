package domain

import (
	"regexp"
	"strings"
)

// modelPrice stores standard API list prices in milli-USD per million tokens.
type modelPrice struct{ input, read, output, write5, write60 int64 }

var modelDateSuffix = regexp.MustCompile(`-(?:20[0-9]{6}|20[0-9]{2}-[0-9]{2}-[0-9]{2})$`)

func lookupModelPrice(model string) modelPrice {
	norm := strings.ToLower(modelDateSuffix.ReplaceAllString(strings.TrimSpace(model), ""))
	switch norm {
	case "gpt-4.1":
		return modelPrice{2000, 500, 8000, 0, 0}
	case "gpt-4.1-mini":
		return modelPrice{400, 100, 1600, 0, 0}
	case "gpt-4o":
		return modelPrice{2500, 1250, 10000, 0, 0}
	case "gpt-4o-mini":
		return modelPrice{150, 75, 600, 0, 0}
	case "o1":
		return modelPrice{15000, 7500, 60000, 0, 0}
	case "gpt-5", "gpt-5-codex", "gpt-5.1", "gpt-5.1-codex", "gpt-5.1-codex-max":
		return modelPrice{1250, 125, 10000, 0, 0}
	case "gpt-5.2", "gpt-5.2-codex", "gpt-5.3-codex":
		return modelPrice{1750, 175, 14000, 0, 0}
	case "gpt-5.4":
		return modelPrice{2500, 250, 15000, 0, 0}
	case "gpt-5.4-mini":
		return modelPrice{750, 75, 4500, 0, 0}
	case "gpt-5.5":
		return modelPrice{5000, 500, 30000, 0, 0}
	case "claude-sonnet-4", "claude-sonnet-4-5", "claude-sonnet-4-6", "claude-3-5-sonnet", "claude-3-7-sonnet":
		return modelPrice{3000, 300, 15000, 3750, 6000}
	case "claude-opus-4", "claude-opus-4-1":
		return modelPrice{15000, 1500, 75000, 18750, 30000}
	case "claude-opus-4-5", "claude-opus-4-6", "claude-opus-4-7", "claude-opus-4-8":
		return modelPrice{5000, 500, 25000, 6250, 10000}
	case "claude-3-5-haiku":
		return modelPrice{800, 80, 4000, 1000, 1600}
	case "claude-haiku-4-5":
		return modelPrice{1000, 100, 5000, 1250, 2000}
	case "gemini-2.5-pro":
		return modelPrice{1250, 125, 10000, 0, 0}
	case "gemini-2.5-flash":
		return modelPrice{300, 30, 2500, 0, 0}
	}

	// Family fallbacks for newer generations and multi-provider models.
	switch {
	case strings.HasPrefix(norm, "claude-opus-"):
		return modelPrice{5000, 500, 25000, 6250, 10000}
	case strings.HasPrefix(norm, "claude-sonnet-"):
		return modelPrice{3000, 300, 15000, 3750, 6000}
	case strings.HasPrefix(norm, "claude-haiku-"):
		return modelPrice{1000, 100, 5000, 1250, 2000}
	case strings.HasPrefix(norm, "gpt-6") && (strings.Contains(norm, "mini") || strings.Contains(norm, "nano") || strings.Contains(norm, "flash")):
		return modelPrice{750, 75, 4500, 0, 0}
	case strings.HasPrefix(norm, "gpt-6"):
		return modelPrice{2500, 250, 15000, 0, 0}
	case strings.HasPrefix(norm, "o3") || strings.HasPrefix(norm, "o4"):
		return modelPrice{2000, 500, 8000, 0, 0}
	case strings.HasPrefix(norm, "gemini-") && strings.Contains(norm, "flash"):
		return modelPrice{300, 30, 2500, 0, 0}
	case strings.HasPrefix(norm, "gemini-"):
		return modelPrice{1250, 125, 10000, 0, 0}
	case strings.HasPrefix(norm, "deepseek-"):
		return modelPrice{270, 70, 1100, 0, 0}
	}
	return modelPrice{}
}

// EstimateAICost estimates API-equivalent cost and cache savings in micro-USD.
// Input tokens include cached + write tokens.
func EstimateAICost(model string, inputTotal, cached, output, writeTotal, writeHour int64) (costMicros, savedMicros int64, ok bool) {
	p := lookupModelPrice(model)
	if p.input == 0 || writeHour < 0 || writeHour > writeTotal {
		return 0, 0, false
	}
	fresh := inputTotal - cached - writeTotal
	if fresh < 0 {
		fresh = max(inputTotal-cached, 0)
		writeTotal = 0
		writeHour = 0
	}
	amount := fresh*p.input + cached*p.read + output*p.output + (writeTotal-writeHour)*p.write5 + writeHour*p.write60
	costMicros = (amount + 500) / 1000
	if cached > 0 && p.input > p.read {
		savedMicros = (cached*(p.input-p.read) + 500) / 1000
	}
	return costMicros, savedMicros, true
}
