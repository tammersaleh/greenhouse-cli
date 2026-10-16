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

// userIDKey is the js-metadata key every page carries. userNameKey and
// userEmailKey are the Zendesk widget's copy of the signed-in user's name
// and email, seen on /dashboard 2026-10-16; neither is required.
const (
	userIDKey    = "Greenhouse.userId"
	userNameKey  = "ZendeskConfig.userName"
	userEmailKey = "ZendeskConfig.userEmail"
)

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

// Identity is who a page says is signed in. UserID is required; UserName
// and Email are nil when the page lacks their keys.
type Identity struct {
	UserID   int64
	UserName *string
	Email    *string
}

// SessionIdentity reads the signed-in user from a page. A missing or
// non-numeric Greenhouse.userId is a ParseError; the name and email keys
// are optional.
func SessionIdentity(body []byte) (*Identity, error) {
	id, err := UserID(body)
	if err != nil {
		return nil, err
	}
	return &Identity{UserID: id, UserName: optionalMetadata(body, userNameKey), Email: optionalMetadata(body, userEmailKey)}, nil
}

// optionalMetadata returns the trimmed value of key, or nil when the key is
// absent or blank.
func optionalMetadata(body []byte, key string) *string {
	v, err := JSMetadata(body, key)
	if err != nil {
		return nil
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return &v
}

func hasClass(attr, class string) bool {
	for _, c := range strings.Fields(attr) {
		if c == class {
			return true
		}
	}
	return false
}
