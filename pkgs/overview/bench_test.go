package main

import "testing"

func BenchmarkFilteredSections(b *testing.B) {
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"all", ""},
		{"search", "editor"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			app := mustTestApp(b)
			app.query = tc.query
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _ = app.filteredSections()
			}
		})
	}
}

func BenchmarkFilteredSettingsPanels(b *testing.B) {
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"all", ""},
		{"search", "fish"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			app := mustTestApp(b)
			app.viewMode = viewSettings
			app.query = tc.query
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = app.filteredSettingsPanels()
			}
		})
	}
}

func BenchmarkFrameOverview(b *testing.B) {
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"all", ""},
		{"search", "editor"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			app := mustTestApp(b)
			app.query = tc.query
			tt := newReducedMotionTester(app, 1280, 900)
			tt.Frame()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tt.Frame()
			}
		})
	}
}

func BenchmarkFrameSettings(b *testing.B) {
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"all", ""},
		{"search", "fish"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			app := mustTestApp(b)
			app.viewMode = viewSettings
			app.query = tc.query
			tt := newReducedMotionTester(app, 1280, 900)
			tt.Frame()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tt.Frame()
			}
		})
	}
}
