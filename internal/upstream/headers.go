package upstream

import (
	"encoding/base64"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/download"
)

// maxTitle is how many bytes of a title are kept, which is plenty for a name.
const maxTitle = 64

// titleOf is what a subscription calls itself. Services send that along for
// clients to show, in a header of its own or as the name of the file.
func titleOf(h http.Header) string {
	title := h.Get("Profile-Title")
	if code, ok := strings.CutPrefix(title, "base64:"); ok {
		text, _ := base64.RawStdEncoding.DecodeString(strings.TrimRight(code, "="))
		title = string(text)
	}
	if title == "" {
		_, params, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
		title = params["filename"]
		for _, ext := range []string{".yaml", ".yml", ".txt"} {
			title = strings.TrimSuffix(title, ext)
		}
	}
	return clientinfo.Clean(title, maxTitle)
}

// usageOf is what a subscription says about its traffic and expiry, as devices
// get it: nothing but the numbers clients know.
func usageOf(h http.Header) string {
	said := map[string]string{}
	for part := range strings.SplitSeq(h.Get("Subscription-Userinfo"), ";") {
		key, value, _ := strings.Cut(part, "=")
		// Some have it as 1.5E+10.
		if n, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil && n >= 0 && n < math.MaxInt64 {
			said[strings.ToLower(strings.TrimSpace(key))] = strconv.FormatInt(int64(n), 10)
		}
	}
	var out []string
	for _, key := range []string{"upload", "download", "total", "expire"} {
		if n, ok := said[key]; ok {
			out = append(out, key+"="+n)
		}
	}
	return strings.Join(out, "; ")
}

// Title is what the copy of a download calls itself; "" when that is nothing,
// or when the copy is from before Mio was started.
func (f *Fetcher) Title(req download.Request) string {
	title, _ := f.titles.Load(req.Key())
	text, _ := title.(string)
	return text
}
