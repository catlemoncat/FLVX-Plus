// Package linepool manages node-bound address inventory. It never changes
// listeners, firewall rules, DNS, or live forwarding state.
package linepool

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const KeyPrefix = "plus_line_node_"
const MaxEntries = 32

var ErrInvalid = errors.New("专线地址池参数无效")
var ErrMissing = errors.New("本地节点不存在")
var ErrConflict = errors.New("配置已被修改，请重新读取后再保存")

// Direct addresses are candidates for the original single-node connectIp field.
// NAT addresses may be explicitly copied into a tunnel draft; inventory saves never modify live rules.
type Entry struct {
	Label      string `json:"label"`
	Kind       string `json:"kind"`
	Mode       string `json:"mode"`
	IP         string `json:"ip"`
	Port       int    `json:"port"`
	ListenIP   string `json:"listenIp"`
	ListenPort int    `json:"listenPort"`
	Note       string `json:"note"`
}
type Result struct {
	Entries  []Entry `json:"entries"`
	Revision int64   `json:"revision"`
	SavedAt  int64   `json:"savedAt"`
}
type record struct {
	Identity string `json:"identity"`
	Result
}
type Store interface {
	NodeIdentity(int64) (string, error)
	Read(string) (string, error)
	Write(string, string, int64) error
}
type Service struct{ Store Store }

// Serializes read-check-write within one panel process. Multi-primary panel
// deployments need a database-level CAS; not supported by this module.
var saveMu sync.Mutex

func Key(id int64) string { return KeyPrefix + strconv.FormatInt(id, 10) }
func plain(s string, max int, required bool) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && (!required || s != "") && strings.IndexFunc(s, unicode.IsControl) < 0
}
func ip(s string) (string, bool) {
	a, e := netip.ParseAddr(strings.TrimSpace(s))
	if e != nil || a.Zone() != "" {
		return "", false
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsLinkLocalUnicast() || a.IsLoopback() {
		return "", false
	}
	return a.String(), true
}
func Normalize(in []Entry) ([]Entry, error) {
	if in == nil || len(in) > MaxEntries {
		return nil, ErrInvalid
	}
	out := make([]Entry, 0, len(in))
	seen := map[string]bool{}
	for _, e := range in {
		e.Label = strings.TrimSpace(e.Label)
		e.Note = strings.TrimSpace(e.Note)
		if !plain(e.Label, 60, true) || !plain(e.Note, 240, false) {
			return nil, ErrInvalid
		}
		switch e.Kind {
		case "ix", "iepl", "public", "private", "other":
		default:
			return nil, ErrInvalid
		}
		var ok bool
		e.IP, ok = ip(e.IP)
		if !ok {
			return nil, ErrInvalid
		}
		switch e.Mode {
		case "direct":
			if e.Port != 0 || strings.TrimSpace(e.ListenIP) != "" || e.ListenPort != 0 {
				return nil, ErrInvalid
			}
			e.ListenIP = ""
		case "nat":
			if e.Port < 1 || e.Port > 65535 || e.ListenPort < 1 || e.ListenPort > 65535 {
				return nil, ErrInvalid
			}
			e.ListenIP, ok = ip(e.ListenIP)
			if !ok {
				return nil, ErrInvalid
			}
		default:
			return nil, ErrInvalid
		}
		k := e.Mode + "/" + e.IP + "/" + strconv.Itoa(e.Port)
		if seen[k] {
			return nil, ErrInvalid
		}
		seen[k] = true
		out = append(out, e)
	}
	return out, nil
}
func (s Service) read(id int64, identity string) (Result, error) {
	raw, err := s.Store.Read(Key(id))
	if err != nil {
		return Result{}, err
	}
	blank := Result{Entries: []Entry{}}
	if raw == "" {
		return blank, nil
	}
	var rec record
	if err = json.Unmarshal([]byte(raw), &rec); err != nil {
		return Result{}, err
	}
	if rec.Identity != identity {
		return blank, nil
	}
	if rec.Revision <= 0 || rec.SavedAt <= 0 {
		return Result{}, ErrInvalid
	}
	rec.Entries, err = Normalize(rec.Entries)
	if err != nil {
		return Result{}, err
	}
	return rec.Result, nil
}
func (s Service) identity(id int64) (string, error) {
	if id <= 0 {
		return "", ErrInvalid
	}
	v, e := s.Store.NodeIdentity(id)
	if e != nil {
		return "", e
	}
	if v == "" {
		return "", ErrMissing
	}
	return v, nil
}
func (s Service) Get(id int64) (Result, error) {
	saveMu.Lock()
	defer saveMu.Unlock()
	identity, err := s.identity(id)
	if err != nil {
		return Result{}, err
	}
	return s.read(id, identity)
}
func (s Service) Save(id, revision int64, entries []Entry) (Result, error) {
	if revision < 0 {
		return Result{}, ErrInvalid
	}
	entries, err := Normalize(entries)
	if err != nil {
		return Result{}, err
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	identity, err := s.identity(id)
	if err != nil {
		return Result{}, err
	}
	current, err := s.read(id, identity)
	if err != nil {
		return Result{}, err
	}
	if current.Revision != revision {
		return Result{}, ErrConflict
	}
	// Re-check identity immediately before storing; a concurrent node replacement
	// after this point remains harmless because readers verify the identity.
	again, err := s.identity(id)
	if err != nil {
		return Result{}, err
	}
	if again != identity {
		return Result{}, ErrConflict
	}
	next := Result{Entries: entries, Revision: current.Revision + 1, SavedAt: time.Now().UnixMilli()}
	raw, err := json.Marshal(record{Identity: identity, Result: next})
	if err != nil {
		return Result{}, err
	}
	if err = s.Store.Write(Key(id), string(raw), next.SavedAt); err != nil {
		return Result{}, err
	}
	return next, nil
}
