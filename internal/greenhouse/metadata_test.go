package greenhouse

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestJSMetadata(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		key     string
		want    string
		wantErr bool
	}{
		{"happy path", "metadata_ok.html", "Greenhouse.userId", "4321709006", false},
		{"route template", "metadata_ok.html", "Routes.dashboard", "/dashboard", false},
		{"reordered attributes, case, and decoys", "metadata_reordered.html", "Greenhouse.userId", "4321709006", false},
		{"uppercase tag and attributes", "metadata_reordered.html", "Routes.dashboard", "/dashboard", false},
		{"entities decoded exactly once", "metadata_escaped.html", "Example.title", `Hiring & Review "Q" &lt;b&gt; café 🌱`, false},
		{"json in attribute", "metadata_escaped.html", "Example.json", `{"a":"x & y"}`, false},
		{"missing key", "metadata_missing.html", "Greenhouse.userId", "", true},
		{"empty body", "", "Greenhouse.userId", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body []byte
			if tt.file != "" {
				body = fixture(t, tt.file)
			}
			got, err := JSMetadata(body, tt.key)
			if tt.wantErr {
				var pe *ParseError
				if !errors.As(err, &pe) {
					t.Fatalf("got %q, %v; want ParseError", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
}

func TestUserID(t *testing.T) {
	id, err := UserID(fixture(t, "metadata_ok.html"))
	if err != nil || id != 4321709006 {
		t.Fatalf("got %d %v", id, err)
	}
	var pe *ParseError
	if _, err := UserID(fixture(t, "metadata_missing.html")); !errors.As(err, &pe) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := UserID([]byte(`<script class="js-metadata" data-key="Greenhouse.userId" data-value="abc"></script>`)); !errors.As(err, &pe) {
		t.Fatalf("non-numeric: %v", err)
	}
}

func TestSessionIdentity(t *testing.T) {
	page := `<script class="js-metadata" data-key="Greenhouse.userId" data-value="4321709006"></script>
<script class="js-metadata" data-key="ZendeskConfig.userName" data-value="Alice &amp; Adams"></script>
<script class="js-metadata" data-key="ZendeskConfig.userEmail" data-value=" alice@example.com "></script>`
	id, err := SessionIdentity([]byte(page))
	if err != nil || id.UserID != 4321709006 || id.UserName == nil || *id.UserName != "Alice & Adams" || id.Email == nil || *id.Email != "alice@example.com" {
		t.Fatalf("got %+v %v", id, err)
	}
	// The name and email keys are optional, and a blank value is nil.
	id, err = SessionIdentity([]byte(`<script class="js-metadata" data-key="Greenhouse.userId" data-value="7"></script>
<script class="js-metadata" data-key="ZendeskConfig.userEmail" data-value=""></script>`))
	if err != nil || id.UserID != 7 || id.UserName != nil || id.Email != nil {
		t.Fatalf("optional keys: %+v %v", id, err)
	}
	// The user id is still required.
	var pe *ParseError
	if _, err := SessionIdentity([]byte(`<script class="js-metadata" data-key="ZendeskConfig.userName" data-value="Alice Adams"></script>`)); !errors.As(err, &pe) {
		t.Fatalf("missing id: %v", err)
	}
}
