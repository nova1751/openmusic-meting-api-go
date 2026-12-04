package nativeadmin

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/scrypt"
)

// Argon2id parameters follow the OWASP minimum (19 MiB, 2 passes, 1 lane).
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32
)

const minPasswordLength = 8

func validPassword(password string) bool {
	return utf8.RuneCountInString(password) >= minPasswordLength && len(password) <= 1024
}

// hashPassword returns a PHC string: $argon2id$v=19$m=…,t=…,p=…$salt$hash.
func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads, b64(salt), b64(key)), nil
}

// verifyPassword checks password against any stored scheme. Hashes imported
// from the Node service or older Go releases verify too, and report that they
// should be replaced with a current Argon2id hash.
func verifyPassword(password, stored string) (ok, rehash bool) {
	switch {
	case strings.HasPrefix(stored, "$argon2id$"):
		return verifyArgon2(password, stored)
	case strings.HasPrefix(stored, "$pbkdf2-sha256$"):
		return verifyPBKDF2(password, stored), true
	case strings.HasPrefix(stored, "scrypt:v1:"):
		return verifyNodeScrypt(password, stored), true
	case strings.HasPrefix(stored, "scrypt$"):
		return verifyNodeScryptBase64(password, stored), true
	case strings.HasPrefix(stored, "$java-hashcode$scrypt$"):
		// Earlier v0.4.0–v0.4.2 imports mislabeled scrypt$ hashes as $java-hashcode$.
		return verifyNodeScryptBase64(password, strings.TrimPrefix(stored, "$java-hashcode$")), true
	case strings.HasPrefix(stored, "$java-hashcode$"):
		return equal(javaHashCode(password), strings.TrimPrefix(stored, "$java-hashcode$")), true
	default:
		return false, false
	}
}

func verifyArgon2(password, stored string) (ok, rehash bool) {
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, false
	}
	var memory, passes uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &passes, &threads); err != nil ||
		memory < 8*1024 || memory > 256*1024 || passes == 0 || passes > 10 || threads == 0 {
		return false, false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) < 16 || len(expected) > 64 {
		return false, false
	}
	actual := argon2.IDKey([]byte(password), salt, passes, memory, threads, uint32(len(expected)))
	ok = subtle.ConstantTimeCompare(actual, expected) == 1
	return ok, memory != argonMemory || passes != argonTime || threads != argonThreads
}

// verifyPBKDF2 accepts $pbkdf2-sha256$i=N$salt$hash with URL-safe base64, the
// format older Go releases stored in go-admin-auth.json.
func verifyPBKDF2(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 5 {
		return false
	}
	iterations, err := strconv.Atoi(strings.TrimPrefix(parts[2], "i="))
	if err != nil || iterations < 100_000 || iterations > 1_000_000 {
		return false
	}
	salt, saltErr := base64.RawURLEncoding.DecodeString(parts[3])
	expected, hashErr := base64.RawURLEncoding.DecodeString(parts[4])
	if saltErr != nil || hashErr != nil || len(salt) < 8 || len(expected) != 32 {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(expected))
	return err == nil && subtle.ConstantTimeCompare(actual, expected) == 1
}

// verifyNodeScrypt checks scrypt:v1:<hex salt>:<hex digest>. Node passed the
// hexadecimal salt string itself as the salt, with its default parameters.
func verifyNodeScrypt(password, stored string) bool {
	salt, digest, ok := strings.Cut(strings.TrimPrefix(stored, "scrypt:v1:"), ":")
	if !ok || len(salt) != 32 || len(digest) != 64 {
		return false
	}
	expected, err := hex.DecodeString(digest)
	if err != nil {
		return false
	}
	actual, err := scrypt.Key([]byte(password), []byte(salt), 16384, 8, 1, len(expected))
	return err == nil && subtle.ConstantTimeCompare(actual, expected) == 1
}

// verifyNodeScryptBase64 checks scrypt$<base64url salt>$<base64url digest>,
// the format newer Node.js releases stored with 16-byte raw salts and 64-byte keys.
func verifyNodeScryptBase64(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 3 || parts[0] != "scrypt" {
		return false
	}
	salt, saltErr := base64.RawURLEncoding.DecodeString(parts[1])
	expected, hashErr := base64.RawURLEncoding.DecodeString(parts[2])
	if saltErr != nil || hashErr != nil || len(salt) != 16 || len(expected) != 64 {
		return false
	}
	actual, err := scrypt.Key([]byte(password), salt, 16384, 8, 1, len(expected))
	return err == nil && subtle.ConstantTimeCompare(actual, expected) == 1
}

// javaHashCode is the 32-bit String.hashCode the earliest Node release
// stored. It is only accepted to upgrade such accounts at their next login.
func javaHashCode(password string) string {
	var hash int32
	for _, unit := range utf16.Encode([]rune(password)) {
		hash = hash*31 + int32(unit)
	}
	return strconv.FormatInt(int64(hash), 16)
}

var dummyHash = sync.OnceValue(func() string {
	hash, _ := hashPassword("unused password for timing")
	return hash
})

// burnPasswordCheck spends the time of a real check so a missing user cannot
// be told apart from a wrong password.
func burnPasswordCheck(password string) { verifyPassword(password, dummyHash()) }

// totpStep returns the time step of a valid 6-digit code for secret, allowing
// one step of clock drift either way.
func totpStep(secret, code string, now time.Time) (int64, bool) {
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return 0, false
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.TrimRight(strings.ToUpper(secret), "="))
	if err != nil || len(key) == 0 {
		return 0, false
	}
	current := now.Unix() / 30
	var matched int64
	for step := current - 1; step <= current+1; step++ {
		var counter [8]byte
		binary.BigEndian.PutUint64(counter[:], uint64(step))
		mac := hmac.New(sha1.New, key)
		mac.Write(counter[:])
		digest := mac.Sum(nil)
		offset := digest[len(digest)-1] & 15
		value := (binary.BigEndian.Uint32(digest[offset:offset+4]) & 0x7fffffff) % 1_000_000
		if subtle.ConstantTimeCompare([]byte(fmt.Sprintf("%06d", value)), []byte(code)) == 1 {
			matched = step
		}
	}
	return matched, matched != 0
}

func newTOTPSecret() (string, error) {
	var b [20]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]), nil
}
