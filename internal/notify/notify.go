// Package notify tells the user about finished tasks and ended cooldowns,
// through a Windows notification and/or a webhook (JSON POST).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	"aip/internal/platform"
	"aip/internal/settings"
)

// Event is the webhook payload.
type Event struct {
	Event   string    `json:"event"` // succeeded | failed | cooldown_reset
	Tool    string    `json:"tool"`
	Profile string    `json:"profile"`
	TaskID  string    `json:"taskId,omitempty"`
	Title   string    `json:"title"`
	Message string    `json:"message"`
	Kind    string    `json:"errorKind,omitempty"`
	At      time.Time `json:"at"`
}

const timeout = 8 * time.Second

// Send delivers e according to cfg; it returns the first delivery error.
func Send(cfg settings.Notify, e Event) error {
	if !cfg.Wants(e.Event) {
		return nil
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	var first error
	if cfg.Toast {
		if err := Toast(e.Title, e.Message); err != nil {
			first = err
		}
	}
	if cfg.Webhook != "" {
		if err := Webhook(cfg.Webhook, e); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Webhook posts e as JSON.
func Webhook(url string, e Event) error {
	body, _ := json.Marshal(e)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "aip")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned %s", resp.Status)
	}
	return nil
}

// toastScript shows a toast with PowerShell's registered app id; the text
// comes from environment variables, so it needs no escaping in the script.
const toastScript = `$ErrorActionPreference='Stop'
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$t = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$n = $t.GetElementsByTagName('text')
$n.Item(0).AppendChild($t.CreateTextNode($env:AIP_TOAST_TITLE)) | Out-Null
$n.Item(1).AppendChild($t.CreateTextNode($env:AIP_TOAST_BODY)) | Out-Null
$id = '{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($id).Show([Windows.UI.Notifications.ToastNotification]::new($t))`

// Toast shows a desktop notification (Windows only).
func Toast(title, body string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	if r := []rune(body); len(r) > 240 {
		body = string(r[:240]) + "…"
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", toastScript)
	cmd.Env = append(os.Environ(), "AIP_TOAST_TITLE="+title, "AIP_TOAST_BODY="+body)
	platform.HideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("toast: %v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}
