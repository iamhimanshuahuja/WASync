package queue

import (
	"context"
	"net"
)

// internetUp is a cheap connectivity probe used only to label the pause
// reason ("internet disconnected" vs "WAHA disconnected").
var internetUp = func(ctx context.Context) bool {
	var d net.Dialer
	for _, addr := range []string{"1.1.1.1:443", "8.8.8.8:443"} {
		c, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}
