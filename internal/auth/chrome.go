package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

// EnvChromePassword skips the keychain prompt for the Chrome Safe Storage
// password. Meant for envsec, never for a file in a repo.
const EnvChromePassword = "GREENHOUSE_CHROME_SAFE_STORAGE_PASSWORD"

// ChromeOptions configures ChromeSessions.
type ChromeOptions struct {
	// UserDataDir defaults to ~/Library/Application Support/Google/Chrome.
	UserDataDir string
	// Profile restricts the search to one profile directory ("Default",
	// "Profile 1"). Empty scans every profile.
	Profile string
	// Host is the exact cookie host_key, e.g. "app6.greenhouse.io".
	Host string
	// Password is the Chrome Safe Storage password. Empty reads
	// GREENHOUSE_CHROME_SAFE_STORAGE_PASSWORD, then the macOS keychain.
	Password string
}

// ChromeSession is one profile's _session_id for the host. The cookie has
// no stored expiry, so the caller validates each over the network.
type ChromeSession struct {
	Profile   string
	SessionID string
}

// ErrNoChromeSession means no profile held a _session_id for the host.
var ErrNoChromeSession = errors.New("no Greenhouse session found in Chrome; sign in to Greenhouse in Chrome first")

// ErrChromeRead means at least one profile could not be read or decrypted
// and none yielded a session. It is distinct from ErrNoChromeSession so a
// wrong keychain password is never reported as "not signed in".
var ErrChromeRead = errors.New("could not read the Greenhouse session from Chrome")

// ChromeSessions decrypts the host's _session_id from every Chrome profile
// that holds one, sorted by profile name.
func ChromeSessions(opts ChromeOptions) ([]ChromeSession, error) {
	if opts.Host == "" {
		return nil, errors.New("host is required")
	}
	if opts.UserDataDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		opts.UserDataDir = filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
	}
	profiles, err := chromeProfiles(opts.UserDataDir, opts.Profile)
	if err != nil {
		return nil, err
	}
	password := opts.Password
	if password == "" {
		password = os.Getenv(EnvChromePassword)
	}
	if password == "" {
		p, err := keychainPassword()
		if err != nil {
			return nil, err
		}
		password = p
	}
	key, err := pbkdf2.Key(sha1.New, password, []byte("saltysalt"), 1003, 16)
	if err != nil {
		return nil, fmt.Errorf("deriving cookie key: %w", err)
	}

	var out []ChromeSession
	var problems []string
	for _, prof := range profiles {
		sid, err := readProfileSession(filepath.Join(opts.UserDataDir, prof, "Cookies"), key, opts.Host)
		if err != nil {
			if opts.Profile != "" {
				return nil, fmt.Errorf("profile %s: %w", prof, err)
			}
			problems = append(problems, prof+": "+err.Error())
			continue
		}
		if sid == "" {
			continue
		}
		out = append(out, ChromeSession{Profile: prof, SessionID: sid})
	}
	if len(out) == 0 {
		if len(problems) > 0 {
			return nil, fmt.Errorf("%w: %s", ErrChromeRead, strings.Join(problems, "; "))
		}
		return nil, ErrNoChromeSession
	}
	return out, nil
}

func chromeProfiles(dir, only string) ([]string, error) {
	if only != "" {
		if _, err := os.Stat(filepath.Join(dir, only, "Cookies")); err != nil {
			return nil, fmt.Errorf("profile %s has no Cookies database under %s", only, dir)
		}
		return []string{only}, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading Chrome user data dir: %w", err)
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if e.Name() == "Default" || strings.HasPrefix(e.Name(), "Profile ") {
			if _, err := os.Stat(filepath.Join(dir, e.Name(), "Cookies")); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil, fmt.Errorf("no Chrome profiles with a Cookies database under %s", dir)
	}
	return out, nil
}

// readProfileSession returns "" when the profile has no _session_id for
// host, and an error when it has one that does not decrypt.
func readProfileSession(cookiesPath string, key []byte, host string) (string, error) {
	tmp, err := copyFile(cookiesPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp) }()

	db, err := sql.Open("sqlite", "file:"+tmp+"?mode=ro")
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }()

	rows, err := db.Query(
		"SELECT value, encrypted_value FROM cookies WHERE host_key = ? AND name = ?",
		host, SessionCookie,
	)
	if err != nil {
		return "", fmt.Errorf("querying cookies: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var decryptErr error
	for rows.Next() {
		var plain string
		var enc []byte
		if err := rows.Scan(&plain, &enc); err != nil {
			return "", err
		}
		if plain != "" {
			return plain, nil
		}
		if len(enc) == 0 {
			continue
		}
		v, err := decryptChromeCookie(enc, key)
		if err != nil {
			decryptErr = fmt.Errorf("decrypting %s: %w", SessionCookie, err)
			continue
		}
		if v != "" {
			return v, nil
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return "", decryptErr
}

// decryptChromeCookie handles the macOS "v10" format: AES-128-CBC with a
// 16-space IV. Chrome 130+ prefixes the plaintext with SHA-256(host_key);
// the prefix is stripped when present.
func decryptChromeCookie(enc, key []byte) (string, error) {
	if len(enc) < 3 || (string(enc[:3]) != "v10" && string(enc[:3]) != "v11") {
		return "", errors.New("unknown cookie encryption version")
	}
	enc = enc[3:]
	if len(enc) == 0 || len(enc)%aes.BlockSize != 0 {
		return "", errors.New("ciphertext is not a multiple of the block size")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	iv := bytes.Repeat([]byte{' '}, aes.BlockSize)
	plain := make([]byte, len(enc))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, enc)
	pad := int(plain[len(plain)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(plain) {
		return "", errors.New("invalid padding (wrong password?)")
	}
	for _, b := range plain[len(plain)-pad:] {
		if int(b) != pad {
			return "", errors.New("invalid padding (wrong password?)")
		}
	}
	plain = plain[:len(plain)-pad]
	if len(plain) > 32 && !isPrintable(plain[:32]) {
		plain = plain[32:]
	}
	return string(plain), nil
}

func isPrintable(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

func keychainPassword() (string, error) {
	out, err := exec.Command("security", "find-generic-password", "-s", "Chrome Safe Storage", "-w").Output()
	if err != nil {
		return "", fmt.Errorf("reading Chrome Safe Storage from keychain (allow the prompt, or set %s): %w", EnvChromePassword, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func copyFile(src string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", fmt.Errorf("opening %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.CreateTemp("", "greenhouse-cookies-*.db")
	if err != nil {
		return "", err
	}
	defer func() { _ = out.Close() }()
	if _, err := io.Copy(out, in); err != nil {
		_ = os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}
