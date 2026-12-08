package models

import (
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	hfOrigin        = "https://huggingface.co"
	DefaultHFMirror = "https://hf-mirror.com"
)

// DownloadURLs returns the ordered list of URLs to try for rawURL.
//
// For Hugging Face URLs (https://huggingface.co/...):
//   - If HF_ENDPOINT or OTTR_HF_MIRROR is set, the configured mirror is tried
//     first with huggingface.co as fallback.
//   - Otherwise huggingface.co is tried first with DefaultHFMirror
//     (https://hf-mirror.com) as automatic fallback when direct access fails
//     or times out (e.g. from Mainland China).
//
// For GitHub release URLs (https://github.com/...):
//   - If OTTR_GH_MIRROR is set (e.g. "https://gh-proxy.com"), the proxied URL
//     is tried first with github.com as fallback.
//
// Every downloaded file is SHA-256 verified against its pinned digest.
func DownloadURLs(rawURL string) []string {
	if strings.HasPrefix(rawURL, hfOrigin+"/") {
		suffix := strings.TrimPrefix(rawURL, hfOrigin)
		if ep := configuredHFEndpoint(); ep != "" {
			mirrorURL := ep + suffix
			if mirrorURL == rawURL {
				return []string{rawURL, DefaultHFMirror + suffix}
			}
			return []string{mirrorURL, rawURL}
		}
		return []string{rawURL, DefaultHFMirror + suffix}
	}
	if strings.HasPrefix(rawURL, "https://github.com/") {
		if proxy := strings.TrimRight(strings.TrimSpace(os.Getenv("OTTR_GH_MIRROR")), "/"); strings.HasPrefix(proxy, "http://") || strings.HasPrefix(proxy, "https://") {
			return []string{proxy + "/" + rawURL, rawURL}
		}
	}
	return []string{rawURL}
}

func configuredHFEndpoint() string {
	for _, key := range []string{"HF_ENDPOINT", "OTTR_HF_MIRROR"} {
		v := strings.TrimSpace(os.Getenv(key))
		if v == "" {
			continue
		}
		switch strings.ToLower(v) {
		case "1", "true", "yes", "cn":
			return DefaultHFMirror
		case "0", "false", "no":
			return ""
		default:
			if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
				return strings.TrimRight(v, "/")
			}
		}
	}
	return ""
}

// DownloadHTTPClient returns an HTTP client whose dial, TLS handshake, and
// response-header timeouts fail fast when an origin is unreachable (so mirror
// fallback triggers promptly), while allowing long streaming body downloads.
func DownloadHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 2 * time.Hour,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}
}
