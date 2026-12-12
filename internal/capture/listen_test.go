//go:build !windows && !(darwin && cgo)

package capture

import "testing"

func TestListenMicrophoneUnsupported(t *testing.T) {
	stop, err := ListenMicrophone("", func(int, int) (LiveWriter, error) {
		t.Fatal("unsupported capture must not open the live writer")
		return nil, nil
	})
	if err == nil || stop != nil {
		t.Fatal("unsupported capture must return an error without a stop function")
	}
}
