package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"aip/internal/platform"
	"aip/internal/profile"
)

const loginTimeout = 15 * time.Minute

// LoginSession is a background `<tool> login` whose output the UI shows,
// so the user can open the sign-in URL (or enter the device code) themselves.
type LoginSession struct {
	ID       string     `json:"id"`
	Tool     string     `json:"tool"`
	Profile  string     `json:"profile"`
	Device   bool       `json:"device"`
	Status   string     `json:"status"` // running | succeeded | failed | canceled
	Output   string     `json:"output"`
	URLs     []string   `json:"urls"`
	Code     string     `json:"code,omitempty"`
	Error    string     `json:"error,omitempty"`
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished,omitempty"`

	cancel context.CancelFunc
}

type logins struct {
	mu      sync.Mutex
	byID    map[string]*LoginSession
	version int
}

var (
	ansiRe   = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)
	urlRe    = regexp.MustCompile(`https?://[^\s"'<>]+`)
	codeRe   = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4,5}\b`)
	localURL = regexp.MustCompile(`^https?://(localhost|127\.0\.0\.1|\[::1\])[:/]`)
)

type loginWriter struct {
	l  *logins
	ls *LoginSession
}

func (w loginWriter) Write(p []byte) (int, error) {
	w.l.mu.Lock()
	defer w.l.mu.Unlock()
	ls := w.ls
	if len(ls.Output) < 64<<10 {
		ls.Output += strings.ReplaceAll(ansiRe.ReplaceAllString(string(p), ""), "\r", "")
	}
	ls.URLs = ls.URLs[:0]
	seen := map[string]bool{}
	for _, u := range urlRe.FindAllString(ls.Output, -1) {
		u = strings.TrimRight(u, ".,;)")
		if localURL.MatchString(u) {
			continue // the CLI's own callback server, not something to open
		}
		if !seen[u] {
			seen[u] = true
			ls.URLs = append(ls.URLs, u)
		}
	}
	if ls.Device {
		if c := codeRe.FindString(ls.Output); c != "" {
			ls.Code = c
		}
	}
	w.l.version++
	return len(p), nil
}

// StartLogin runs the adapter's login command for the profile in the background.
func (s *Service) StartLogin(tool, name string, device bool) (LoginSession, error) {
	a, p, err := s.find(tool, name)
	if err != nil {
		return LoginSession{}, err
	}
	if p.IsDefault {
		return LoginSession{}, errors.New("log in to the default profile with the tool itself")
	}
	if err := profile.CheckIsolation(a, p); err != nil {
		return LoginSession{}, err
	}
	if a.LoginInteractive {
		return LoginSession{}, errors.New("this tool's login uses an interactive menu; open it in a terminal window instead")
	}
	args, err := s.LoginArgs(tool, name, device)
	if err != nil {
		return LoginSession{}, err
	}
	exe, err := exec.LookPath(a.Executable)
	if err != nil {
		return LoginSession{}, fmt.Errorf("%s not found on PATH", a.Executable)
	}
	if err := platform.CheckBatchArgs(exe, args); err != nil {
		return LoginSession{}, err
	}

	s.logins.mu.Lock()
	for _, ls := range s.logins.byID {
		if ls.Tool == tool && ls.Profile == name && ls.Status == "running" {
			s.logins.mu.Unlock()
			return LoginSession{}, errors.New("a login for this profile is already running")
		}
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	ctx, cancel := context.WithTimeout(s.ctx, loginTimeout)
	ls := &LoginSession{ID: hex.EncodeToString(b), Tool: tool, Profile: name, Device: device,
		Status: "running", URLs: []string{}, Started: time.Now(), cancel: cancel}
	s.logins.byID[ls.ID] = ls
	s.logins.version++
	s.logins.mu.Unlock()

	cmd := platform.Command(ctx, exe, args...)
	cmd.Env = platform.MergeEnv(a.ProfileEnv(p.Home, p.IsDefault))
	w := loginWriter{&s.logins, ls}
	cmd.Stdout, cmd.Stderr = w, w
	cmd.Cancel = func() error { return platform.KillTree(cmd.Process) }
	cmd.WaitDelay = 3 * time.Second
	platform.HideWindow(cmd)
	if err := cmd.Start(); err != nil {
		cancel()
		s.finishLogin(ls, "failed", err.Error())
		return s.Login(ls.ID)
	}
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer cancel()
		err := cmd.Wait()
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			s.finishLogin(ls, "canceled", "")
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			s.finishLogin(ls, "failed", "timed out")
		case err != nil:
			s.finishLogin(ls, "failed", err.Error())
		default:
			s.finishLogin(ls, "succeeded", "")
		}
	}()
	time.Sleep(300 * time.Millisecond) // let the first output (URL/code) arrive
	return s.Login(ls.ID)
}

func (s *Service) finishLogin(ls *LoginSession, status, msg string) {
	s.logins.mu.Lock()
	defer s.logins.mu.Unlock()
	now := time.Now()
	ls.Status, ls.Error, ls.Finished = status, msg, &now
	s.logins.version++
}

func (s *Service) Login(id string) (LoginSession, error) {
	s.logins.mu.Lock()
	defer s.logins.mu.Unlock()
	ls, ok := s.logins.byID[id]
	if !ok {
		return LoginSession{}, fmt.Errorf("login session %q not found", id)
	}
	cp := *ls
	cp.URLs = append([]string{}, ls.URLs...)
	return cp, nil
}

// Logins lists sessions of the last hour, newest first.
func (s *Service) Logins() []LoginSession {
	s.logins.mu.Lock()
	defer s.logins.mu.Unlock()
	out := []LoginSession{}
	for id, ls := range s.logins.byID {
		if ls.Finished != nil && time.Since(*ls.Finished) > time.Hour {
			delete(s.logins.byID, id)
			continue
		}
		cp := *ls
		cp.URLs = append([]string{}, ls.URLs...)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

func (s *Service) CancelLogin(id string) error {
	s.logins.mu.Lock()
	ls, ok := s.logins.byID[id]
	s.logins.mu.Unlock()
	if !ok {
		return fmt.Errorf("login session %q not found", id)
	}
	ls.cancel()
	return nil
}

// LoginsVersion changes whenever any login session changes.
func (s *Service) LoginsVersion() int {
	s.logins.mu.Lock()
	defer s.logins.mu.Unlock()
	return s.logins.version
}
