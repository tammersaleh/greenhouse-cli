// Package greenhouse decodes what the Greenhouse web app serves: js-metadata
// page constants, react-rails props, and server-rendered tables. It never
// talks to the network; internal/api does.
package greenhouse

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// ParseError means a page lacked the markup the endpoint served during
// discovery. It is never an empty result.
type ParseError struct {
	What string
}

func (e *ParseError) Error() string { return "parse error: " + e.What }

// userIDKey is the js-metadata key every page carries.
const userIDKey = "Greenhouse.userId"

// JSMetadata returns the data-value of the page's
// <script class="js-metadata" data-key=key data-value=...> element. The
// tokenizer decodes attribute entities once; the value is returned as-is.
func JSMetadata(body []byte, key string) (string, error) {
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return "", &ParseError{What: fmt.Sprintf("no js-metadata element with data-key %q", key)}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			if string(name) != "script" || !hasAttr {
				continue
			}
			var isMeta, keyMatch bool
			var value string
			for {
				k, v, more := z.TagAttr()
				switch string(k) {
				case "class":
					isMeta = hasClass(string(v), "js-metadata")
				case "data-key":
					keyMatch = string(v) == key
				case "data-value":
					value = string(v)
				}
				if !more {
					break
				}
			}
			if isMeta && keyMatch {
				return value, nil
			}
		}
	}
}

// UserID reads the numeric Greenhouse.userId from a page.
func UserID(body []byte) (int64, error) {
	v, err := JSMetadata(body, userIDKey)
	if err != nil {
		return 0, err
	}
	id, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return 0, &ParseError{What: fmt.Sprintf("%s is not numeric", userIDKey)}
	}
	return id, nil
}

func hasClass(attr, class string) bool {
	for _, c := range strings.Fields(attr) {
		if c == class {
			return true
		}
	}
	return false
}
