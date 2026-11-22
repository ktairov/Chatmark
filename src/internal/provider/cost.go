package provider

import "chatmark/internal/conversation"

// Costs distinguishes an itemized total from a subtotal observed before failure.
type Costs struct {
	Total    *float64
	Reported *float64
}

type requestCosts struct {
	sum      float64
	reported bool
	missing  bool
}

func (c *requestCosts) add(cost *float64) {
	if cost == nil || !conversation.ValidCost(*cost) {
		c.missing = true
		return
	}
	c.reported = true
	c.sum += *cost
}

func (c requestCosts) summary() Costs {
	if !c.reported || !conversation.ValidCost(c.sum) {
		return Costs{}
	}
	result := Costs{Reported: &c.sum}
	if !c.missing {
		result.Total = result.Reported
	}
	return result
}

// ResponseCost combines a request's costs with the existing reply when continuing.
func (c Costs) ResponseCost(previous *float64, continuing, failed bool) *float64 {
	if !continuing {
		if failed {
			return c.Reported
		}
		return c.Total
	}
	var combined requestCosts
	combined.add(previous)
	if failed {
		combined.add(c.Reported)
		return combined.summary().Reported
	}
	combined.add(c.Total)
	return combined.summary().Total
}
