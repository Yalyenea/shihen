package domain

import (
	"regexp"
	"strings"
)

// modelPrice stores API-equivalent estimates in milli-USD per million tokens.
type modelPrice struct{ input, read, output, write5, write60 int64 }

var modelDateSuffix = regexp.MustCompile(`-(?:20[0-9]{6}|20[0-9]{2}-[0-9]{2}-[0-9]{2})$`)

func lookupModelPrice(model string, inputTotal int64) modelPrice {
	norm := strings.ToLower(modelDateSuffix.ReplaceAllString(strings.TrimSpace(model), ""))
	switch norm {
	case "gpt-6.3-astra":
		// API-equivalent estimate calibrated against per-request cost exports.
		// The long-context tier applies to the whole request, including reads.
		if inputTotal > 272_000 {
			return modelPrice{16000, 800, 60000, 0, 0}
		}
		return modelPrice{8000, 400, 40000, 10000, 0}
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
	case "gemini-4-neon":
		return modelPrice{3000, 150, 15000, 0, 0}
	case "claude-sonnet-5-5-low":
		return modelPrice{2000, 100, 10000, 0, 0}
	case "gemini-2.5-pro":
		return modelPrice{1250, 125, 10000, 0, 0}
	case "gemini-2.5-flash":
		return modelPrice{300, 30, 2500, 0, 0}
	}

	return modelPrice{}
}

// EstimateAICost estimates API-equivalent cost in micro-USD.
// Input tokens include cached + write tokens.
func EstimateAICost(model string, inputTotal, cached, output, writeTotal, writeHour int64) (int64, bool) {
	p := lookupModelPrice(model, inputTotal)
	if p.input == 0 || writeHour < 0 || writeHour > writeTotal || cached < 0 || output < 0 || (writeTotal > writeHour && p.write5 == 0) || (writeHour > 0 && p.write60 == 0) {
		return 0, false
	}
	fresh := inputTotal - cached - writeTotal
	if fresh < 0 {
		return 0, false
	}
	amount := fresh*p.input + cached*p.read + output*p.output + (writeTotal-writeHour)*p.write5 + writeHour*p.write60
	return (amount + 500) / 1000, true
}
