package license

import (
	"context"
	"time"
)

// Plan is the workspace's current license as reported by the license server.
type Plan struct {
	Status      string    `json:"status"` // active | expired
	PlanID      string    `json:"planId"`
	PlanName    string    `json:"planName"`
	Quota       int       `json:"quota"`
	Used        int       `json:"used"`
	MaxDevices  int       `json:"maxDevices"`
	PeriodStart time.Time `json:"periodStart"`
	PeriodEnd   time.Time `json:"periodEnd"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// WAHA is the connection an operator configured for the workspace.
type WAHA struct {
	BaseURL string `json:"baseUrl"`
	Session string `json:"session"`
	APIKey  string `json:"apiKey"`
}

// DeviceConfig is what the license server tells an activated device.
type DeviceConfig struct {
	DeviceName    string `json:"deviceName"`
	WorkspaceName string `json:"workspaceName"`
	License       *Plan  `json:"license"`
	WAHA          *WAHA  `json:"waha"`
}

// FetchConfig asks the device-config edge function for the current plan and
// WAHA connection. ErrNotActive means the device was revoked.
func FetchConfig(ctx context.Context, baseURL, deviceToken, appVersion string) (DeviceConfig, error) {
	var out DeviceConfig
	c := NewCloud(baseURL, deviceToken)
	c.HTTP.Timeout = 10 * time.Second
	err := c.post(ctx, "device-config", map[string]string{"appVersion": appVersion}, &out)
	return out, err
}
