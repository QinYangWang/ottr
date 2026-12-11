package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestConfigureUpdater(t *testing.T) {
	previous := mygo.Updater.Prereleases()
	t.Cleanup(func() { mygo.Updater.SetPrereleases(previous) })
	for _, tt := range []struct {
		name, version string
		prereleases   bool
	}{
		{"nightly", "0.1.0-nightly.1796966006.g861347bac354", true},
		{"stable", "0.1.0", false},
		{"development", "", false},
		{"other prerelease", "0.1.0-beta.1", false},
		{"build metadata", "0.1.0+build-nightly.1", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			configureUpdater(tt.version)
			if got := mygo.Updater.Prereleases(); got != tt.prereleases {
				t.Errorf("Updater.Prereleases() = %t for %q, want %t", got, tt.version, tt.prereleases)
			}
		})
	}
}
