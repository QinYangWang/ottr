package native

import (
	"errors"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
)

type onboardingPermissionBackend struct {
	stubBackend
	screenRequests atomic.Int32
	deviceRequests chan permissionflow.Permission
	deviceAccess   atomic.Int32
	deviceResult   permissionflow.Status
}

type onboardingCameraBackend struct {
	stubBackend
	requests atomic.Int32
	err      error
}

func (b *onboardingCameraBackend) ProbeCamera() error {
	b.requests.Add(1)
	return b.err
}

func TestOnboardingProbesCameraOnClick(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		text string
	}{
		{name: "ready", text: "Ready"},
		{name: "unavailable", err: errors.New("camera access denied"), text: "Camera unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &onboardingCameraBackend{err: tc.err}
			a := &App{Rec: &capture.Recorder{Backend: b}}
			tt := ui.NewTester(func(c *ui.Context) {
				a.drain()
				a.onboardCameraRow(c, a.applyTheme(c))
			}, WideWidth, WideHeight)
			if b.requests.Load() != 0 {
				t.Fatal("onboarding opened the camera before a click")
			}
			if err := tt.Click("Allow"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, tt, tc.text)
			if b.requests.Load() != 1 || tt.HasText("Allow") {
				t.Fatalf("unexpected camera state after %d requests: %q", b.requests.Load(), tt.Texts())
			}
			if runtime.GOOS == "windows" && tc.err != nil && !tt.HasText("Open Settings") {
				t.Fatalf("missing camera privacy settings action: %q", tt.Texts())
			}
		})
	}
}

func (b *onboardingPermissionBackend) ScreenAccess() bool { return b.screenRequests.Load() > 0 }

func (b *onboardingPermissionBackend) RequestScreenAccess() bool {
	b.screenRequests.Add(1)
	return true
}

func (b *onboardingPermissionBackend) DeviceAccess(permissionflow.Permission) permissionflow.Status {
	return permissionflow.Status(b.deviceAccess.Load())
}

func (b *onboardingPermissionBackend) RequestDeviceAccess(device permissionflow.Permission) error {
	b.deviceAccess.Store(int32(b.deviceResult))
	b.deviceRequests <- device
	return nil
}

func TestOnboardingRequestsCapturePermissionsOnClick(t *testing.T) {
	for _, tc := range []struct {
		title  string
		screen bool
		device permissionflow.Permission
	}{
		{title: "System audio", screen: true},
		{title: "Microphone", device: permissionflow.Microphone},
		{title: "Camera", device: permissionflow.Camera},
	} {
		t.Run(tc.title, func(t *testing.T) {
			b := &onboardingPermissionBackend{deviceRequests: make(chan permissionflow.Permission, 2), deviceResult: permissionflow.Granted}
			b.deviceAccess.Store(int32(permissionflow.NotDetermined))
			a := &App{Rec: &capture.Recorder{Backend: b}, screenGranted: !tc.screen}
			tt := ui.NewTester(func(c *ui.Context) {
				a.drain()
				a.onboardPermissionsStep(c, a.applyTheme(c))
			}, WideWidth, WideHeight)
			tt.Frame()
			if b.screenRequests.Load() != 0 || len(b.deviceRequests) != 0 {
				t.Fatal("onboarding requested access before a click")
			}
			row, ok := tt.Find(tc.title)
			button, hasAllow := tt.Find("Allow")
			if !ok || !hasAllow {
				t.Fatalf("missing permission controls: %q", tt.Texts())
			}
			tt.ClickAt(button.X+button.W/2, row.Y+row.H)
			if tc.screen {
				waitUntil(t, tt, "screen and system audio did not become ready", func() bool {
					return a.screenGranted && b.screenRequests.Load() == 1 && !tt.HasText("Turn on Ottr in System Settings, then reopen Ottr.")
				})
				if len(b.deviceRequests) != 0 {
					t.Fatal("system audio requested access to a device")
				}
				return
			}
			waitUntil(t, tt, "no device permission requested", func() bool {
				return len(b.deviceRequests) > 0 && !a.onboardRequesting
			})
			if got := <-b.deviceRequests; got != tc.device || b.screenRequests.Load() != 0 {
				t.Fatalf("requested device %v, want %v and no screen request", got, tc.device)
			}
		})
	}
}

func TestOnboardingDoesNotRequestDeniedPermissionAgain(t *testing.T) {
	b := &onboardingPermissionBackend{deviceRequests: make(chan permissionflow.Permission, 2), deviceResult: permissionflow.Denied}
	b.deviceAccess.Store(int32(permissionflow.NotDetermined))
	a := &App{Rec: &capture.Recorder{Backend: b}}
	tt := ui.NewTester(func(c *ui.Context) {
		a.drain()
		a.onboardCameraRow(c, a.applyTheme(c))
	}, WideWidth, WideHeight)
	if err := tt.Click("Allow"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "camera is still requesting after denial", func() bool {
		return len(b.deviceRequests) == 1 && !a.onboardRequesting
	})
	if tt.HasText("Allow") || tt.HasText("Ready") {
		t.Fatalf("denied permission offered an invalid action: %q", tt.Texts())
	}
	if (runtime.GOOS == "darwin" || runtime.GOOS == "windows") && !tt.HasText("Open Settings") {
		t.Fatalf("denied permission did not offer system settings: %q", tt.Texts())
	}
}
