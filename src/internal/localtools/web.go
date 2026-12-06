package localtools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("3fff::/20"),
}
var globalIPv6 = netip.MustParsePrefix("2000::/3")

func publicIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsGlobalUnicast() && !addr.IsPrivate() && addr.Zone() == "" && (!addr.Is6() || globalIPv6.Contains(addr)) &&
		!slices.ContainsFunc(nonPublic, func(prefix netip.Prefix) bool { return prefix.Contains(addr) })
}
func webURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || len(raw) > 4096 {
		return nil, errors.New("Expected a public HTTP(S) URL without credentials")
	}
	if p := u.Port(); p != "" && (u.Scheme == "https" && p != "443" || u.Scheme == "http" && p != "80") {
		return nil, errors.New("Only standard HTTP and HTTPS ports are supported")
	}
	if addr, err := netip.ParseAddr(u.Hostname()); err == nil && !publicIP(addr) {
		return nil, errors.New("Private or local network addresses are unavailable")
	}
	return u, nil
}

func dialPublic(ctx context.Context, network, endpoint string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return nil, err
	}
	var addresses []netip.Addr
	if addr, err := netip.ParseAddr(host); err == nil {
		addresses = []netip.Addr{addr}
	} else {
		addresses, err = net.DefaultResolver.LookupNetIP(ctx, "ip", strings.TrimSuffix(host, ".")+".")
		if err != nil {
			return nil, errors.New("Could not resolve public host")
		}
	}
	if len(addresses) == 0 || slices.ContainsFunc(addresses, func(a netip.Addr) bool { return !publicIP(a) }) {
		return nil, errors.New("Host resolved to a private, local or reserved address")
	}
	dialer := net.Dialer{Timeout: 8 * time.Second}
	for _, a := range addresses {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(a.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("Could not connect to public host")
}

func publicClient(timeout time.Duration, allowRedirect bool) *http.Client {
	transport := &http.Transport{DialContext: dialPublic, TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 12 * time.Second}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !allowRedirect || len(via) >= 5 {
			return errors.New("Web redirect is unavailable or exceeds the limit")
		}
		_, err := webURL(req.URL.String())
		return err
	}}
}

func getWeb(ctx context.Context, client *http.Client, u *url.URL, headers map[string]string, limit int64) ([]byte, *http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, errors.New("Invalid web request")
	}
	req.Header.Set("User-Agent", "Chatmark/0.1")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, errors.New("Web request failed or the destination is unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("Web service returned HTTP %d", response.StatusCode)
	}
	if response.ContentLength > limit {
		return nil, nil, errors.New("Web response is too large")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, nil, errors.New("Web response was interrupted or is too large")
	}
	return data, response, nil
}

func webSearch(ctx context.Context, key, query string) (any, error) {
	query = strings.TrimSpace(query)
	if key == "" {
		return nil, errors.New("Add a Brave Search API key first")
	}
	if query == "" || utf8.RuneCountInString(query) > 600 || len(strings.Fields(query)) > 75 {
		return nil, errors.New("Invalid web search query")
	}
	u, _ := url.Parse("https://api.search.brave.com/res/v1/web/search")
	u.RawQuery = url.Values{"q": {query}, "count": {"5"}, "text_decorations": {"false"}}.Encode()
	client := publicClient(15*time.Second, false)
	defer client.CloseIdleConnections()
	data, _, err := getWeb(ctx, client, u, map[string]string{"Accept": "application/json", "X-Subscription-Token": key}, 1<<20)
	if err != nil {
		return nil, err
	}
	var response struct {
		Web struct {
			Results []struct{ Title, URL, Description string }
		}
	}
	if err = json.Unmarshal(data, &response); err != nil {
		return nil, errors.New("Invalid Brave Search response")
	}
	results := []map[string]string{}
	for _, r := range response.Web.Results {
		if len(results) == 5 {
			break
		}
		if _, err := webURL(r.URL); err == nil {
			results = append(results, map[string]string{"title": clip(r.Title, 250), "url": r.URL, "snippet": clip(r.Description, 500)})
		}
	}
	return map[string]any{"query": query, "results": results}, nil
}

func (s *Session) readWeb(ctx context.Context, a args) (any, error) {
	u, err := webURL(a.URL)
	if err != nil {
		return nil, err
	}
	if a.Query != "" && a.Offset != 0 {
		return nil, errors.New("Query selection and sequential offsets are separate modes")
	}
	client := publicClient(30*time.Second, true)
	defer client.CloseIdleConnections()
	data, response, err := getWeb(ctx, client, u, nil, pdfLimit)
	if err != nil {
		return nil, err
	}
	final := response.Request.URL
	contentType := response.Header.Get("Content-Type")
	mimeType, _, _ := mime.ParseMediaType(contentType)
	var text, format string
	pages := 0
	switch {
	case mimeType == "application/pdf" || bytes.HasPrefix(data, []byte("%PDF-")):
		extracted, err := s.extractPDF(ctx, data)
		if err != nil {
			return nil, err
		}
		text, format, pages = extracted.Text, "pdf", extracted.Pages
	case mimeType == "text/html" || mimeType == "application/xhtml+xml" || mimeType == "" && bytes.HasPrefix(bytes.ToLower(bytes.TrimSpace(data)), []byte("<")):
		source, err := decodeWeb(data, contentType, true)
		if err != nil {
			return nil, err
		}
		text, err = htmlMarkdown(source, final)
		if err != nil {
			return nil, err
		}
		format = "html"
	case strings.HasPrefix(mimeType, "text/") || mimeType == "":
		text, err = decodeWeb(data, contentType, false)
		if err != nil {
			return nil, err
		}
		format = "text"
	default:
		return nil, errors.New("Unsupported web document format")
	}
	result := webContent(text, a)
	result["url"], result["format"] = final.String(), format
	if pages > 0 {
		result["page_count"] = pages
		result["note"] = "PDF text extraction does not reconstruct the original page layout."
	}
	return result, nil
}

func decodeWeb(data []byte, contentType string, isHTML bool) (string, error) {
	_, params, _ := mime.ParseMediaType(contentType)
	label := params["charset"]
	hasBOM := bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) || bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF})
	if label != "" && !hasBOM {
		if enc, _ := charset.Lookup(label); enc == nil {
			return "", errors.New("Unsupported web text encoding")
		}
	}
	enc, name, certain := charset.DetermineEncoding(data, contentType)
	if !certain && (!isHTML || utf8.Valid(data)) || name == "utf-8" {
		clean := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
		if !utf8.Valid(clean) {
			return "", errors.New("Web text is not valid UTF-8")
		}
		return string(clean), nil
	}
	decoded, err := enc.NewDecoder().Bytes(data)
	if err != nil || strings.ContainsRune(string(decoded), utf8.RuneError) {
		return "", errors.New("Malformed web text encoding")
	}
	return strings.TrimPrefix(string(decoded), "\uFEFF"), nil
}

func webContent(text string, a args) map[string]any {
	runes := []rune(text)
	limit := a.Limit
	if limit == 0 {
		limit = 12000
	}
	limit = min(limit, 12000)
	// Encoding ampersands, quotes and control characters can expand the JSON.
	quotedBudget := func(content string) string {
		for len(content) > 30000 || !fitsWebJSON(content) {
			r := []rune(content)
			content = string(r[:len(r)*3/4])
		}
		return content
	}
	result := map[string]any{"total_chars": len(runes), "next_offset": nil}
	query := strings.TrimSpace(a.Query)
	if query != "" && len(runes) > limit {
		ranked := rank(textChunks(text, "", 0), query)
		ranked = ranked[:min(5, len(ranked))]
		var buf strings.Builder
		ranges := []map[string]int{}
		remaining := min(limit, 4000)
		for _, c := range ranked {
			if remaining < 1 {
				break
			}
			part := quotedBudget(string(runes[c.start:min(c.end, c.start+remaining)]))
			used := utf8.RuneCountInString(part)
			if used == 0 {
				continue
			}
			ranges = append(ranges, map[string]int{"start": c.start, "end": c.start + used})
			buf.WriteString(part + "\n\n")
			remaining -= used + 2
		}
		result["selection_only"], result["retrieval"], result["matched_chunks"], result["ranges"] = true, "bm25", len(ranges), ranges
		result["content"] = buf.String()
	} else {
		start := min(a.Offset, len(runes))
		part := quotedBudget(string(runes[start : start+min(limit, len(runes)-start)]))
		next := start + utf8.RuneCountInString(part)
		result["content"] = part
		if next < len(runes) {
			result["next_offset"] = next
		}
	}
	result["returned_chars"] = utf8.RuneCountInString(result["content"].(string))
	return result
}

func fitsWebJSON(content string) bool {
	data, _ := json.Marshal(content)
	return len(data) <= 24000
}

func htmlMarkdown(source string, base *url.URL) (string, error) {
	root, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", errors.New("Could not parse HTML")
	}
	var find func(*html.Node, string, int) *html.Node
	find = func(n *html.Node, tag string, depth int) *html.Node {
		if depth > 100 {
			return nil
		}
		if n.Type == html.ElementNode && n.Data == tag {
			return n
		}
		for node := n.FirstChild; node != nil; node = node.NextSibling {
			if result := find(node, tag, depth+1); result != nil {
				return result
			}
		}
		return nil
	}
	for _, tag := range []string{"article", "main", "body"} {
		if n := find(root, tag, 0); n != nil {
			root = n
			break
		}
	}
	var out strings.Builder
	var render func(*html.Node, int)
	render = func(n *html.Node, depth int) {
		if depth > 100 || out.Len() > pdfLimit {
			return
		}
		if n.Type == html.TextNode {
			if words := strings.Fields(n.Data); len(words) > 0 {
				out.WriteString(strings.Join(words, " "))
				out.WriteByte(' ')
			}
			return
		}
		switch n.Data {
		case "script", "style", "nav", "footer", "noscript", "svg", "form", "template":
			return
		case "h1", "h2", "h3", "h4", "h5", "h6":
			out.WriteString("\n\n" + strings.Repeat("#", int(n.Data[1]-'0')) + " ")
		case "p", "div", "section", "tr", "br", "blockquote", "pre":
			out.WriteString("\n\n")
		case "li":
			out.WriteString("\n- ")
		case "td", "th":
			out.WriteString(" | ")
		case "a":
			for _, attr := range n.Attr {
				if attr.Key != "href" {
					continue
				}
				if ref, err := base.Parse(attr.Val); err == nil {
					if _, err = webURL(ref.String()); err == nil {
						out.WriteByte('[')
						for child := n.FirstChild; child != nil; child = child.NextSibling {
							render(child, depth+1)
						}
						out.WriteString("](" + ref.String() + ") ")
						return
					}
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			render(child, depth+1)
		}
	}
	render(root, 0)
	if out.Len() > pdfLimit {
		return "", errors.New("Converted page is too large")
	}
	return strings.TrimSpace(out.String()), nil
}
