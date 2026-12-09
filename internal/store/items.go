package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"proxyprobe/internal/parse"
)

// AddResult counts what a chunk of proxies did to a check. Skipped includes
// the parser's skipped count and proxies beyond the cap; proxies already in
// the check are in neither count.
type AddResult struct{ Accepted, Skipped int }

// Item is one proxy of a check. Proxy carries decrypted credentials, so an
// Item is only built inside the worker, right before dialling.
type Item struct {
	ID    string
	Proxy parse.Proxy
}

// storedItem is the form an item takes in Redis. Cred is the sealed
// "user\x00pass" and is absent when the proxy has no credentials.
type storedItem struct {
	Scheme string `json:"scheme"`
	Host   string `json:"host"`
	Port   uint16 `json:"port"`
	Cred   string `json:"cred,omitempty"`
}

// itemIDBytes gives 96-bit random item ids, so collisions within a check of
// 30,000 items are negligible.
const itemIDBytes = 12

// Add stores more proxies in a pending check. Proxies already in the check
// are ignored and those beyond parse.MaxProxies count as skipped. A started
// check gives ErrStarted.
func (s *Store) Add(ctx context.Context, id uuid.UUID, proxies []parse.Proxy, skipped, invalid int) (AddResult, error) {
	_, nowMS := s.nowMS()
	return s.add(ctx, id, nowMS, 0, nil, proxies, skipped, invalid)
}

// add runs the add script; with meta set it creates the check first.
func (s *Store) add(ctx context.Context, id uuid.UUID, nowMS, expiresMS int64, meta []any, proxies []parse.Proxy, skipped, invalid int) (AddResult, error) {
	args := make([]any, 0, 7+len(meta)+3*len(proxies))
	args = append(args, nowMS, expiresMS, skipped, invalid, parse.MaxProxies, TombstoneTTL.Milliseconds(), len(meta)/2)
	args = append(args, meta...)
	enc, err := s.encodeItems(proxies)
	if err != nil {
		return AddResult{}, err
	}
	args = append(args, enc...)

	keys := []string{metaKey(id), itemsKey(id), orderKey(id), dedupeKey(id), seenKey(id)}
	v, err := addScript.Run(ctx, s.rdb, keys, args...).Slice()
	if err != nil {
		return AddResult{}, fmt.Errorf("store: add: %w", err)
	}
	if code, _ := v[0].(string); code != "ok" {
		return AddResult{}, s.codeErr(ctx, id, code)
	}
	acc, _ := v[1].(int64)
	skip, _ := v[2].(int64)
	return AddResult{Accepted: int(acc), Skipped: int(skip)}, nil
}

// encodeItems turns proxies into itemID, dedupe MAC, item JSON triples,
// dropping repeats within the chunk. Credentials are sealed; only the MAC of
// the dedupe key, never the key itself, leaves this function.
func (s *Store) encodeItems(proxies []parse.Proxy) ([]any, error) {
	ids := make([]byte, itemIDBytes*len(proxies))
	if _, err := rand.Read(ids); err != nil {
		return nil, fmt.Errorf("store: item ids: %w", err)
	}
	seen := make(map[string]struct{}, len(proxies))
	out := make([]any, 0, 3*len(proxies))
	for i, p := range proxies {
		mac := s.box.MAC("dedupe", []byte(p.Key()))
		if _, dup := seen[mac]; dup {
			continue
		}
		seen[mac] = struct{}{}
		it := storedItem{Scheme: p.Scheme, Host: p.Host, Port: p.Port}
		if p.HasAuth() {
			it.Cred = s.box.Seal([]byte(p.Username + "\x00" + p.Password))
		}
		js, err := json.Marshal(it)
		if err != nil {
			return nil, err
		}
		itemID := base64.RawURLEncoding.EncodeToString(ids[i*itemIDBytes : (i+1)*itemIDBytes])
		out = append(out, itemID, mac, js)
	}
	return out, nil
}

// Item returns one proxy of a check with its credentials decrypted.
func (s *Store) Item(ctx context.Context, id uuid.UUID, itemID string) (Item, error) {
	var exp *redis.SliceCmd
	var raw *redis.StringCmd
	_, err := s.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		exp = p.HMGet(ctx, metaKey(id), "expiresAt")
		raw = p.HGet(ctx, itemsKey(id), itemID)
		return nil
	})
	if err != nil && !errors.Is(err, redis.Nil) {
		return Item{}, fmt.Errorf("store: item: %w", err)
	}
	if exp.Val()[0] == nil {
		return Item{}, s.missing(ctx, id)
	}
	expires, err := msField(exp.Val()[0])
	if err != nil {
		return Item{}, err
	}
	if !s.now().Before(expires) {
		return Item{}, ErrExpired
	}
	if errors.Is(raw.Err(), redis.Nil) {
		return Item{}, ErrNotFound
	}
	var it storedItem
	if err := json.Unmarshal([]byte(raw.Val()), &it); err != nil {
		return Item{}, fmt.Errorf("store: item %s: malformed", itemID)
	}
	p := parse.Proxy{Scheme: it.Scheme, Host: it.Host, Port: it.Port}
	if it.Cred != "" {
		plain, err := s.box.Open(it.Cred)
		if err != nil {
			return Item{}, fmt.Errorf("store: item %s: cannot decrypt credentials", itemID)
		}
		user, pass, ok := bytes.Cut(plain, []byte{0})
		if !ok {
			return Item{}, fmt.Errorf("store: item %s: malformed credentials", itemID)
		}
		p.Username, p.Password = string(user), string(pass)
	}
	return Item{ID: itemID, Proxy: p}, nil
}
