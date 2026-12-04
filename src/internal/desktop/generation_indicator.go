package desktop

import (
	"time"

	"github.com/egoist/mygo/ui"
)

func generationIndicator(c *ui.Context, label string, size, stroke float32) ui.Element {
	accent := c.Theme().Accent
	return ui.Box(c).Size(size, size).Shrink(0).Role(ui.RoleImage).Label(label).
		Draw(func(p *ui.Painter, r ui.Rect) {
			const turn = 850 * time.Millisecond
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			radius := (r.W - stroke) / 2
			p.Stroke(r, accent.Alpha(.25), r.W/2, stroke)
			// Keep the activity indicator animated when Reduce Motion is enabled.
			angle := -135 + 360*float32(p.Now().UnixNano()%int64(turn))/float32(turn)
			p.AnimationFrameRate(60)
			var arc ui.Path
			arc.Circle(cx, cy, radius).Trim(0, .5).Cap(ui.ButtCap)
			p.Transform(ui.Rotation(angle), cx, cy, func() {
				p.StrokePath(&arc, stroke, accent)
			})
		})
}
