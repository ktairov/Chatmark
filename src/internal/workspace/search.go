package workspace

import (
	"context"
	"os"
	"slices"
	"strings"
	"unicode"

	"chatmark/internal/conversation"
)

const searchCacheBytes = 8 << 20

type searchItem struct {
	path string
	info os.FileInfo
	text string
}

type searchCache struct {
	items []searchItem // Least recently used first.
	bytes int
}

// ClearSearchCache drops cached plaintext after refreshes and document changes.
func (s *Store) ClearSearchCache() {
	s.searchCacheMu.Lock()
	defer s.searchCacheMu.Unlock()
	s.searchEpoch++
	s.searchCache = searchCache{}
}

// Match reads at most one conversation at a time, only for a full-text query.
// Entries never retain message bodies. The shared LRU is bounded by bytes and
// entry count; oversized conversations are searched without being cached.
func (s *Store) Match(ctx context.Context, e Entry, query string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	if Matches(e, needle) {
		return true, nil
	}
	if e.Encrypted || strings.HasPrefix(needle, "tag:") {
		return false, nil
	}
	s.searchMu.Lock()
	defer s.searchMu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	path, err := s.safe(e.Path)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	s.searchCacheMu.Lock()
	epoch := s.searchEpoch
	cache := &s.searchCache
	for i, item := range cache.items {
		if item.path != e.Path {
			continue
		}
		cache.items = slices.Delete(cache.items, i, i+1)
		cache.bytes -= len(item.text)
		if os.SameFile(info, item.info) && info.Size() == item.info.Size() && info.ModTime().Equal(item.info.ModTime()) {
			cache.items = append(cache.items, item)
			cache.bytes += len(item.text)
			s.searchCacheMu.Unlock()
			return strings.Contains(item.text, needle), nil
		}
		break
	}
	s.searchCacheMu.Unlock()
	file, err := s.Read(e.Path)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	// Recheck protection after reading; the sidebar may predate a disk change.
	if file.Document.Meta.Encrypted {
		return false, nil
	}
	text := searchableText(file.Document.Messages)
	s.searchCacheMu.Lock()
	defer s.searchCacheMu.Unlock()
	if epoch == s.searchEpoch && len(text) <= searchCacheBytes {
		for len(cache.items) > 0 && (cache.bytes+len(text) > searchCacheBytes || len(cache.items) >= 256) {
			cache.bytes -= len(cache.items[0].text)
			cache.items[0] = searchItem{}
			cache.items = cache.items[1:]
		}
		cache.items = append(cache.items, searchItem{e.Path, info, text})
		cache.bytes += len(text)
	}
	return strings.Contains(text, needle), nil
}

// Matches searches an already loaded document without changing any shared cache.
func (f File) Matches(query string) bool {
	e := f.ListingEntry()
	if Matches(e, query) {
		return true
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	return !e.Encrypted && !strings.HasPrefix(needle, "tag:") && strings.Contains(searchableText(f.Document.Messages), needle)
}

func searchableText(messages []conversation.Message) string {
	var size int
	for _, message := range messages {
		if message.State == "" || message.State == "active" {
			size += len(message.Content) + 1
		}
	}
	var text strings.Builder
	text.Grow(size)
	for _, message := range messages {
		if message.State == "" || message.State == "active" {
			for _, r := range message.Content {
				text.WriteRune(unicode.ToLower(r))
			}
			text.WriteByte('\n')
		}
	}
	return text.String()
}
