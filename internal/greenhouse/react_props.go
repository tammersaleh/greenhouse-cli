package greenhouse

import (
	"bytes"
	"encoding/json"
	"fmt"

	"golang.org/x/net/html"
)

// ReactProps returns the data-react-props JSON of the react-rails element
// whose data-react-class is exactly class. The tokenizer decodes the
// attribute's entities once; the value is returned as-is and only checked
// to be JSON. A page without the component, or with props that are not
// JSON, is a ParseError.
func ReactProps(body []byte, class string) (json.RawMessage, error) {
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return nil, &ParseError{What: fmt.Sprintf("no element with data-react-class %q", class)}
		case html.StartTagToken, html.SelfClosingTagToken:
			_, hasAttr := z.TagName()
			if !hasAttr {
				continue
			}
			var classMatch bool
			var props []byte
			for {
				k, v, more := z.TagAttr()
				switch string(k) {
				case "data-react-class":
					classMatch = string(v) == class
				case "data-react-props":
					props = append([]byte(nil), v...)
				}
				if !more {
					break
				}
			}
			if !classMatch {
				continue
			}
			if !json.Valid(props) {
				return nil, &ParseError{What: fmt.Sprintf("data-react-props of %q is not JSON", class)}
			}
			return json.RawMessage(props), nil
		}
	}
}
