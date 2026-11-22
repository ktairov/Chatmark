package desktop

import (
	"math/big"
	"strconv"
	"strings"

	"chatmark/internal/conversation"
	"github.com/egoist/mygo/ui"
)

func recordedConversationCost(messages []conversation.Message) *float64 {
	var total float64
	var found bool
	for _, message := range messages {
		if message.Cost != nil && conversation.ValidCost(*message.Cost) {
			total += *message.Cost
			found = true
		}
	}
	if !found || !conversation.ValidCost(total) {
		return nil
	}
	return &total
}

func (a *app) costLabel(c *ui.Context, cost *float64, tooltip string, size float32) {
	if cost == nil || !conversation.ValidCost(*cost) {
		return
	}
	ui.Text(c, formatCost(*cost, strings.HasPrefix(a.language(), "ru"))).
		FontSize(size).TextColor(c.Theme().TextMuted).SingleLine().Shrink(0).Tooltip(a.t(tooltip))
}

func formatCost(cost float64, russian bool) string {
	if cost == 0 {
		cost = 0
	}
	// Round the shortest decimal representation like Intl.NumberFormat.
	decimal, _ := new(big.Rat).SetString(strconv.FormatFloat(cost, 'f', -1, 64))
	dollars, cents, _ := strings.Cut(decimal.FloatString(3), ".")
	group := ","
	if russian {
		group = "\u00a0"
	}
	var amount strings.Builder
	for i, digit := range dollars {
		if i > 0 && (len(dollars)-i)%3 == 0 {
			amount.WriteString(group)
		}
		amount.WriteRune(digit)
	}
	if russian {
		return amount.String() + "," + cents + "\u00a0$"
	}
	return "$" + amount.String() + "." + cents
}
