package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func srgbChannelToLinear(c uint8) float64 {
	v := float64(c) / 255.0
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func relativeLuminance(c ui.Color) float64 {
	return 0.2126*srgbChannelToLinear(c.R) +
		0.7152*srgbChannelToLinear(c.G) +
		0.0722*srgbChannelToLinear(c.B)
}

// contrastRatioOver computes the WCAG 2.2 sRGB contrast ratio of fg
// alpha-composited over opaque background bg.
func contrastRatioOver(fg, bg ui.Color) float64 {
	comp := fg
	if comp.A < 255 {
		comp = fg.Over(bg)
	}
	l1 := relativeLuminance(comp)
	l2 := relativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestNonTextContrastTokens(t *testing.T) {
	const minNonTextContrast = 3.00

	modes := []struct {
		name string
		dark bool
		hc   bool
	}{
		{"light", false, false},
		{"dark", true, false},
		{"light-high-contrast", false, true},
		{"dark-high-contrast", true, true},
	}

	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			pal := paletteFor(mode.dark, mode.hc)
			theme := buildUITheme(pal, ui.Preferences{HighContrast: mode.hc})

			if pal.FocusRing.A != 255 {
				t.Fatalf("pal.FocusRing must be opaque, got A=%d", pal.FocusRing.A)
			}
			if theme.Focus.A != 255 {
				t.Fatalf("theme.Focus must be opaque, got A=%d", theme.Focus.A)
			}
			if theme.Focus != pal.FocusRing {
				t.Fatalf("theme.Focus=%+v != pal.FocusRing=%+v", theme.Focus, pal.FocusRing)
			}
			if theme.Border != pal.ControlBorder {
				t.Fatalf("theme.Border=%+v != pal.ControlBorder=%+v", theme.Border, pal.ControlBorder)
			}
			if theme.ScrollbarStyle.Thumb != pal.ScrollbarThumb {
				t.Fatalf("theme.ScrollbarStyle.Thumb=%+v != pal.ScrollbarThumb=%+v", theme.ScrollbarStyle.Thumb, pal.ScrollbarThumb)
			}

			surfaces := []struct {
				name string
				bg   ui.Color
			}{
				{"Bg", pal.Bg},
				{"Card", pal.Card},
				{"Rail", pal.Rail},
				{"Track", pal.Track},
				{"Soft", pal.Soft},
				{"Pudding", pal.Pudding},
			}

			for _, s := range surfaces {
				if r := contrastRatioOver(pal.FocusRing, s.bg); r < minNonTextContrast {
					t.Errorf("FocusRing on %s: contrast %.2f:1 < %.2f:1", s.name, r, minNonTextContrast)
				}
				if r := contrastRatioOver(theme.Focus, s.bg); r < minNonTextContrast {
					t.Errorf("theme.Focus on %s: contrast %.2f:1 < %.2f:1", s.name, r, minNonTextContrast)
				}
				if r := contrastRatioOver(pal.ControlBorder, s.bg); r < minNonTextContrast {
					t.Errorf("ControlBorder on %s: contrast %.2f:1 < %.2f:1", s.name, r, minNonTextContrast)
				}
				if r := contrastRatioOver(pal.ControlBorderHover, s.bg); r < minNonTextContrast {
					t.Errorf("ControlBorderHover on %s: contrast %.2f:1 < %.2f:1", s.name, r, minNonTextContrast)
				}
			}

			scrollSurfaces := []struct {
				name string
				bg   ui.Color
			}{
				{"Bg", pal.Bg},
				{"Rail", pal.Rail},
			}
			for _, s := range scrollSurfaces {
				if r := contrastRatioOver(theme.ScrollbarStyle.Thumb, s.bg); r < minNonTextContrast {
					t.Errorf("ScrollbarStyle.Thumb on %s: contrast %.2f:1 < %.2f:1", s.name, r, minNonTextContrast)
				}
				if r := contrastRatioOver(theme.ScrollbarStyle.Hover, s.bg); r < minNonTextContrast {
					t.Errorf("ScrollbarStyle.Hover on %s: contrast %.2f:1 < %.2f:1", s.name, r, minNonTextContrast)
				}
				if r := contrastRatioOver(theme.ScrollbarStyle.Active, s.bg); r < minNonTextContrast {
					t.Errorf("ScrollbarStyle.Active on %s: contrast %.2f:1 < %.2f:1", s.name, r, minNonTextContrast)
				}
			}
		})
	}
}

func TestHighContrastAndDesktopPreferences(t *testing.T) {
	for _, tc := range []struct {
		name      string
		themeMode ThemeMode
		dark      bool
	}{
		{"light", ThemeLight, false},
		{"dark", ThemeDark, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := mustTestApp(t)
			app.themeMode = tc.themeMode
			tt := newReducedMotionTester(app, 1280, 900)

			stdTheme := app.cachedTheme
			stdPal := app.cachedPal
			if stdTheme == nil {
				t.Fatalf("expected initial cachedTheme")
			}
			if stdPal.HighContrast || app.cachedHighContrast {
				t.Fatalf("expected standard mode initially")
			}
			stdBorderRatio := contrastRatioOver(stdTheme.Border, stdPal.Card)
			stdThumbRatio := contrastRatioOver(stdTheme.ScrollbarStyle.Thumb, stdPal.Bg)
			stdFocusRatio := contrastRatioOver(stdTheme.Focus, stdPal.Bg)
			stdFontSize := stdTheme.FontSize

			// Enable HighContrast + non-zero system Accent + TextScale.
			tt.SetPreferences(ui.Preferences{
				ReduceMotion: true,
				HighContrast: true,
				Accent:       ui.Hex("#0066ff"),
				TextScale:    1.25,
			})
			tt.Frame()

			hcTheme := app.cachedTheme
			hcPal := app.cachedPal
			if hcTheme == stdTheme {
				t.Fatalf("expected cachedTheme to rebuild when HighContrast/TextScale changes")
			}
			if !hcPal.HighContrast || !app.cachedHighContrast {
				t.Fatalf("expected HighContrast=true in cached palette and cache key")
			}
			if hcTheme.Focus.A != 255 || hcPal.FocusRing.A != 255 {
				t.Fatalf("expected opaque focus ring in HighContrast, got theme=%d pal=%d", hcTheme.Focus.A, hcPal.FocusRing.A)
			}
			if hcTheme.Accent != stdPal.Caramel {
				t.Fatalf("expected Caramel accent %+v to be preserved despite desktop Accent preference, got %+v", stdPal.Caramel, hcTheme.Accent)
			}
			if got, want := hcTheme.FontSize, stdFontSize*1.25; math.Abs(float64(got-want)) > 0.01 {
				t.Fatalf("expected FontSize scaled to %.2f, got %.2f", want, got)
			}

			hcBorderRatio := contrastRatioOver(hcTheme.Border, hcPal.Card)
			hcThumbRatio := contrastRatioOver(hcTheme.ScrollbarStyle.Thumb, hcPal.Bg)
			hcFocusRatio := contrastRatioOver(hcTheme.Focus, hcPal.Bg)
			if hcBorderRatio <= stdBorderRatio {
				t.Errorf("expected HighContrast border contrast (%.2f:1) > standard (%.2f:1)", hcBorderRatio, stdBorderRatio)
			}
			if hcThumbRatio <= stdThumbRatio {
				t.Errorf("expected HighContrast scrollbar contrast (%.2f:1) > standard (%.2f:1)", hcThumbRatio, stdThumbRatio)
			}
			if hcFocusRatio <= stdFocusRatio {
				t.Errorf("expected HighContrast focus contrast (%.2f:1) > standard (%.2f:1)", hcFocusRatio, stdFocusRatio)
			}

			// Re-rendering with unchanged preferences reuses the cached theme pointer.
			tt.Frame()
			if app.cachedTheme != hcTheme {
				t.Fatalf("expected cachedTheme reuse when preferences are unchanged")
			}

			// Turning HighContrast back off restores standard contrast on the next frame.
			tt.SetPreferences(ui.Preferences{
				ReduceMotion: true,
				HighContrast: false,
				TextScale:    1,
			})
			tt.Frame()
			if app.cachedTheme == hcTheme || app.cachedPal.HighContrast || app.cachedHighContrast {
				t.Fatalf("expected disabling HighContrast to rebuild standard theme")
			}
		})
	}
}
