// Package instance enforces a single running WASync per OS user.
//
// The primary instance holds an exclusive OS file lock (flock on Unix,
// LockFileEx on Windows) for its whole lifetime; the OS releases it if the
// process crashes, so there are no stale locks. The primary also writes
// instance.json with its current port and a secret. A second launch fails to
// take the lock, reads instance.json and asks the primary (over loopback,
// authenticated by the secret) to open a fresh dashboard tab, then exits.
package instance

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

var ErrAlreadyRunning = errors.New("another WASync instance is running")

type Info struct {
	PID    int    `json:"pid"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
	Secret string `json:"secret"`
}

type Lock struct {
	f        *os.File
	infoPath string
	Secret   string
}

// Acquire takes the single-instance lock in dir.
func Acquire(dir string) (*Lock, error) {
	f, err := os.OpenFile(filepath.Join(dir, "wasync.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, ErrAlreadyRunning
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		f.Close()
		return nil, err
	}
	return &Lock{f: f, infoPath: filepath.Join(dir, "instance.json"), Secret: hex.EncodeToString(b)}, nil
}

// Publish records where this instance is listening. Call on every port change.
func (l *Lock) Publish(host string, port int) error {
	b, _ := json.Marshal(Info{PID: os.Getpid(), Host: host, Port: port, Secret: l.Secret})
	tmp := l.infoPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.infoPath)
}

func (l *Lock) Release() {
	_ = os.Remove(l.infoPath)
	_ = unlockFile(l.f)
	_ = l.f.Close()
}

func ReadInfo(dir string) (Info, error) {
	var info Info
	b, err := os.ReadFile(filepath.Join(dir, "instance.json"))
	if err != nil {
		return info, err
	}
	return info, json.Unmarshal(b, &info)
}

// ActivateExisting asks the running instance to open its dashboard. It retries
// briefly because the primary may still be starting up.
func ActivateExisting(dir string) error {
	var lastErr error
	client := &http.Client{Timeout: 3 * time.Second}
	for i := 0; i < 20; i++ {
		info, err := ReadInfo(dir)
		if err == nil && info.Port > 0 {
			url := "http://" + info.Host + ":" + strconv.Itoa(info.Port) + "/internal/activate"
			req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(nil))
			req.Header.Set("X-WASync-Instance-Secret", info.Secret)
			resp, err := client.Do(req)
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode == http.StatusNoContent {
					return nil
				}
				err = fmt.Errorf("activate returned %s", resp.Status)
			}
			lastErr = err
		} else {
			lastErr = err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("could not reach running instance: %w", lastErr)
}
