package provider

import (
	"time"
	"unicode/utf8"
)

// GenerationRate measures output after the first text or reasoning chunk.
// Its zero value is ready to use for a new request.
type GenerationRate struct {
	first  time.Time
	chars  int
	output *uint64
}

func (r *GenerationRate) Observe(delta Delta, now time.Time) {
	if delta.Usage.Output != nil {
		r.output = delta.Usage.Output
	}
	if delta.Content == "" && delta.Reasoning == "" {
		return
	}
	if r.first.IsZero() {
		r.first = now
	}
	r.chars += utf8.RuneCountInString(delta.Content) + utf8.RuneCountInString(delta.Reasoning)
}

func (r GenerationRate) Estimate(now time.Time) *float64 {
	return r.rate(now, uint64((r.chars+3)/4))
}

func (r GenerationRate) Final(now time.Time) *float64 {
	if r.output == nil {
		return r.Estimate(now)
	}
	return r.rate(now, *r.output)
}

func (r GenerationRate) rate(now time.Time, tokens uint64) *float64 {
	if r.first.IsZero() || !now.After(r.first) {
		return nil
	}
	value := float64(tokens) / now.Sub(r.first).Seconds()
	return &value
}
