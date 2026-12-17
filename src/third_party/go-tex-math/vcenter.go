// Copyright (c) the go-tex/math authors.
// SPDX-License-Identifier: BSD-3-Clause

package math

// \vcenter{vbox} (tex.web §1167 appends a vcenter noad in math mode) is set by
// make_vcenter, tex.web §736: with v = height+depth the box is moved so that it is
// centred on the math axis, height := axis_height + v/2 and depth := v − height.
// The width is untouched. The noad is an Ord atom (§1167 appends it by
// tail_append(new_noad) with the default ord type).
//
// The body here is read as one braced group: this layer parses the formula text
// itself, so the vbox's content is whatever the group typesets to.
func (e *engine) vcenter(b *box, px float64) *box {
	v := b.h + b.d
	h := e.axis(px) + v/2
	d := v - h
	out := newBox(clsOrd)
	// Y points DOWN: lowering the content so that its bottom edge goes from depth
	// b.d to depth d moves it by d - b.d.
	place(out, b, 0, d-b.d)
	out.w = b.w
	out.h, out.d = h, d
	return out
}
