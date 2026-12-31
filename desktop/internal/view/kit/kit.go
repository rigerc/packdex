// Package kit contains small shared desktop UI helpers.
package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ErrorBlock renders an error message and optional hint.
func ErrorBlock(message, hint string) {
	if message == "" {
		return
	}
	ui.Column().Style(s.Padding(10), s.Gap(4), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6)).Children(func() {
		ui.Text(message).Style(s.TextColor(s.Palette.Danger))
		if hint != "" {
			ui.Text(hint).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
	})
}

// Muted shows muted helper text.
func Muted(text string) {
	ui.Text(text).Style(s.TextColor(s.Palette.TextMuted))
}
