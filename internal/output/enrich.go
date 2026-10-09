package output

import (
	"strings"
	"time"
)

// enrichTimestamps adds an *_iso sibling next to any created_at, updated_at,
// fulfilled_at, or *_ts field whose value is an epoch number (seconds or
// milliseconds). Greenhouse returns ISO strings or human dates; RFC 3339 values are already the ISO
// form, so those are left alone rather than duplicated.
func enrichTimestamps(v any) {
	switch val := v.(type) {
	case map[string]any:
		add := map[string]string{}
		for k, child := range val {
			if isTimestampKey(k) {
				if iso, ok := epochToISO(child); ok {
					add[k+"_iso"] = iso
				}
			}
			enrichTimestamps(child)
		}
		for k, iso := range add {
			val[k] = iso
		}
	case []any:
		for _, item := range val {
			enrichTimestamps(item)
		}
	}
}

func isTimestampKey(k string) bool {
	return k == "ts" || strings.HasSuffix(k, "_ts") || strings.HasSuffix(k, "_at")
}

func epochToISO(v any) (string, bool) {
	f, ok := v.(float64)
	if !ok {
		return "", false
	}
	sec := int64(f)
	if sec > 4102444800 { // past year 2100: milliseconds
		sec /= 1000
	}
	if sec < 946684800 || sec > 4102444800 {
		return "", false
	}
	return time.Unix(sec, 0).UTC().Format(time.RFC3339), true
}
