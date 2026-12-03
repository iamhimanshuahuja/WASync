package license

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"
)

var (
	ErrInvalidCode  = errors.New("activation code is invalid, expired or already used")
	ErrDeviceLimit  = errors.New("this license has no free device slots; revoke a device in the portal first")
	ErrInsecureURL  = errors.New("cloud URL must use https (http is allowed only for 127.0.0.1/localhost)")
	ErrInvalidCloud = errors.New("cloud URL is not a valid URL")
)

// Activation is the result of exchanging a one-time activation code.
type Activation struct {
	DeviceToken   string
	WorkspaceName string
}

// ValidateCloudURL accepts https URLs, and plain http only on loopback so the
// device token is never sent in clear text over a network.
func ValidateCloudURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", ErrInvalidCloud
	}
	switch u.Scheme {
	case "https":
	case "http":
		h := u.Hostname()
		if ip := net.ParseIP(h); !(h == "localhost" || (ip != nil && ip.IsLoopback())) {
			return "", ErrInsecureURL
		}
	default:
		return "", ErrInvalidCloud
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// Platform is this OS in the control plane's vocabulary.
func Platform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	default:
		return "linux"
	}
}

// Activate exchanges an operator-issued code for a device token via the
// activate-device edge function. The token is returned once; the caller
// stores it in the OS keychain.
func Activate(ctx context.Context, baseURL, code, deviceName, appVersion string) (Activation, error) {
	base, err := ValidateCloudURL(baseURL)
	if err != nil {
		return Activation{}, err
	}
	b, _ := json.Marshal(map[string]string{
		"code": strings.TrimSpace(code), "name": deviceName, "platform": Platform(), "appVersion": appVersion,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/activate-device", bytes.NewReader(b))
	if err != nil {
		return Activation{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return Activation{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	var out struct {
		DeviceToken   string `json:"deviceToken"`
		WorkspaceName string `json:"workspaceName"`
		Error         string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode >= 300 || out.DeviceToken == "" {
		switch out.Error {
		case "invalid_code":
			return Activation{}, ErrInvalidCode
		case "license_expired":
			return Activation{}, ErrExpired
		case "device_limit_reached":
			return Activation{}, ErrDeviceLimit
		}
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusNotFound {
			return Activation{}, fmt.Errorf("%w: HTTP %d", ErrUnavailable, resp.StatusCode)
		}
		return Activation{}, fmt.Errorf("activation failed: HTTP %d %s", resp.StatusCode, out.Error)
	}
	return Activation{DeviceToken: out.DeviceToken, WorkspaceName: out.WorkspaceName}, nil
}
