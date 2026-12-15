package main

import (
	"go/parser"
	"go/token"
	"go/version"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The only cryptography the API's own code may use (decision 0007). Nothing here relies on an elliptic
// curve or RSA: what Ambar signs, it signs with HMAC; what it encrypts, it encrypts with AES-256-GCM;
// public-key cryptography, if it ever comes, is ML-KEM or ML-DSA. A new entry needs a decision.
var allowedCrypto = map[string]string{
	"crypto/rand":   "every secret, token and code",
	"crypto/sha256": "fingerprints, token hashes, HMAC",
	"crypto/sha512": "HMAC and hashes where SHA-384/512 is asked for",
	"crypto/sha3":   "hashes where SHA-3 is asked for",
	"crypto/hmac":   "everything Ambar signs and checks itself",
	"crypto/subtle": "constant-time comparison",
	"crypto/hkdf":   "deriving keys from one secret",
	"crypto/aes":    "AES-256-GCM only, with crypto/cipher",
	"crypto/cipher": "AES-256-GCM only",
	"crypto/mlkem":  "post-quantum encapsulation (ML-KEM)",
	"crypto/mldsa":  "post-quantum signatures",
	"crypto/hpke":   "only with MLKEM768X25519, MLKEM768 or MLKEM1024",

	"golang.org/x/crypto/argon2": "password hashing (Argon2id), if passwords ever exist",
}

// math/rand is fine for jitter and nothing else; secrets come from crypto/rand.
var jitterOnly = map[string]bool{
	"mail/retry.go": true,
}

// Cryptography by another name: libraries that sign or encrypt with curves or RSA (JWT, JOSE, NaCl).
var cryptoByAnotherName = regexp.MustCompile(`(?i)(^|/)(crypto|jwt|jws|jwe|jwk|jose|nacl|circl)([/.-]|$)`)

// Settings that turn the post-quantum TLS defaults off or skip certificate checks.
var weakTLS = regexp.MustCompile(`CurvePreferences|InsecureSkipVerify|tlsmlkem|tlssecpmlkem`)

func TestCryptoStaysPostQuantum(t *testing.T) {
	fset := token.NewFileSet()

	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != "." && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if weak := weakTLS.FindString(string(src)); weak != "" {
			t.Errorf("%s sets %s: keep Go's TLS defaults (hybrid ML-KEM key exchange, verified certificates); see decision 0007", path, weak)
		}

		file, err := parser.ParseFile(fset, path, src, parser.ImportsOnly)
		if err != nil {
			return err
		}

		for _, spec := range file.Imports {
			imp, _ := strconv.Unquote(spec.Path.Value)
			switch {
			case strings.HasPrefix(imp, "math/rand"):
				if !jitterOnly[filepath.ToSlash(path)] {
					t.Errorf("%s imports %s: secrets come from crypto/rand; add the file to jitterOnly only if it just adds jitter", path, imp)
				}
			case allowedCrypto[imp] != "":
			case strings.HasPrefix(imp, "crypto/") || cryptoByAnotherName.MatchString(imp):
				t.Errorf("%s imports %s, which is not in allowedCrypto: curves, RSA and JWT stay out of Ambar's code (decision 0007)", path, imp)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The go line in go.mod sets the runtime defaults: from go1.26, every TLS connection the API opens offers
// X25519MLKEM768, SecP256r1MLKEM768 and SecP384r1MLKEM1024. A godebug line could switch them off.
func TestTLSDefaultsArePostQuantum(t *testing.T) {
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}

	goLine := regexp.MustCompile(`(?m)^go (\S+)$`).FindSubmatch(mod)
	if goLine == nil || version.Compare("go"+string(goLine[1]), "go1.26") < 0 {
		t.Errorf("go.mod must declare go 1.26 or later, so TLS offers every hybrid post-quantum key exchange by default")
	}
	if weakTLS.Match(mod) {
		t.Errorf("go.mod turns a TLS default off; see decision 0007")
	}
}
