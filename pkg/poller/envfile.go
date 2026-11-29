package poller

import (
	"bytes"
	"encoding"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"golift.io/cnfg"
)

const (
	// envFileSuffix is the standard Docker Secrets environment variable suffix.
	envFileSuffix = "_FILE"
	// envTag matches golift.io/cnfg's default struct tag ("xml").
	envTag = "xml"
	// maxEnvFileSize bounds secret file reads to 1 MiB.
	maxEnvFileSize = 1 << 20
)

var errEnvFileNulByte = errors.New("file contains NUL byte")

// UnmarshalENV parses environment variables with the given prefix into target
// using golift.io/cnfg, expanding <KEY>_FILE Docker Secrets variables before
// unmarshaling without mutating the process environment.
//
// Resolution rules for each environment variable matching <prefix>_<KEY>_FILE:
//   - Direct schema match wins: if the full variable name itself maps to a
//     configuration field on target (for example, any *_file path field) or to
//     an open-ended scalar map key, it is passed through literally and never
//     read as a secret file.
//   - Target validation: _FILE expansion only applies when stripping _FILE
//     produces a key that maps to a configuration field on target; unrelated
//     variables (such as UP_CONFIG_FILE) are ignored.
//   - Precedence: a non-empty direct variable (<KEY>) takes precedence over
//     <KEY>_FILE without opening the file. If <KEY> is unset or empty, a
//     non-empty <KEY>_FILE overrides any value loaded from a config file.
//   - Empty or whitespace-only _FILE values are ignored cleanly.
//   - Regular-file enforcement: targets must resolve to regular files (symlinks
//     such as Docker Secrets and Kubernetes ..data mounts are followed; read-only
//     0444/0440 modes are allowed; directories, FIFOs, sockets, and devices are
//     rejected), are capped at 1 MiB, and must not contain NUL bytes.
//   - Trailing \r and \n characters are trimmed from file contents while
//     preserving intentional spaces and internal newlines.
//   - Missing, unreadable, non-regular, oversized, or NUL-containing files
//     return an error naming the variable and path; file contents are never
//     logged or included in error messages.
//   - Existing file:// values in direct variables are passed through untouched.
func UnmarshalENV(target any, prefix string) (bool, error) {
	pfx := strings.TrimSuffix(strings.ToUpper(prefix), "_")

	pairs, err := resolveEnvFiles(os.Environ(), target, pfx)
	if err != nil {
		return false, err
	}

	env := &cnfg.ENV{
		Pfx: pfx,
		Tag: envTag,
	}

	return env.UnmarshalMap(pairs, target)
}

func resolveEnvFiles(environ []string, target any, prefix string) (map[string]string, error) {
	var (
		pairs    map[string]string
		fileKeys []string
	)

	pfxPrefix := ""
	if prefix != "" {
		pfxPrefix = prefix + "_"
	}

	for _, entry := range environ {
		key, val, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			continue
		}

		if prefix != "" && key != prefix && !strings.HasPrefix(key, pfxPrefix) {
			continue
		}

		if pairs == nil {
			pairs = make(map[string]string)
		}

		pairs[key] = val

		if strings.HasSuffix(key, envFileSuffix) && (prefix == "" || strings.HasPrefix(key, pfxPrefix)) {
			fileKeys = append(fileKeys, key)
		}
	}

	if target == nil || len(fileKeys) == 0 {
		return pairs, nil
	}

	targetType := reflect.TypeOf(target)

	slices.Sort(fileKeys)

	for _, key := range fileKeys {
		// Never hijack an env key that legitimately maps to a config field
		// (e.g. a *_file path option or an open-ended scalar map key).
		if matchesConfigEnvKey(targetType, key, prefix) {
			continue
		}

		baseKey := strings.TrimSuffix(key, envFileSuffix)
		if baseKey == "" || !matchesConfigEnvKey(targetType, baseKey, prefix) {
			continue
		}

		filePath := pairs[key]

		// Drop the consumed *_FILE indirection key from the map passed to cnfg.
		delete(pairs, key)

		// A direct non-empty env var takes precedence without reading the file.
		if directVal, ok := pairs[baseKey]; ok && directVal != "" {
			continue
		}

		if strings.TrimSpace(filePath) == "" {
			continue
		}

		val, err := readEnvFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("reading env file %s (%s): %w", key, filePath, err)
		}

		pairs[baseKey] = val
	}

	return pairs, nil
}

func readEnvFile(filePath string) (string, error) {
	// Stat before Open so non-regular paths (such as POSIX FIFOs without a
	// writer) fail immediately instead of blocking inside open(O_RDONLY).
	// os.Stat follows symlinks, preserving Docker Secrets and Kubernetes ..data mounts.
	info, err := os.Stat(filePath)
	if err != nil {
		return "", err
	}

	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file (%s)", info.Mode().Type())
	}

	if info.Size() > maxEnvFileSize {
		return "", fmt.Errorf("file size %d exceeds maximum %d bytes", info.Size(), maxEnvFileSize)
	}

	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	// Re-verify the opened file descriptor to close the pre-open TOCTOU window.
	info, err = f.Stat()
	if err != nil {
		return "", err
	}

	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file (%s)", info.Mode().Type())
	}

	if info.Size() > maxEnvFileSize {
		return "", fmt.Errorf("file size %d exceeds maximum %d bytes", info.Size(), maxEnvFileSize)
	}

	var data []byte
	defer func() {
		clear(data)
	}()

	data, err = io.ReadAll(io.LimitReader(f, maxEnvFileSize+1))
	if err != nil {
		return "", err
	}

	if int64(len(data)) > maxEnvFileSize {
		return "", fmt.Errorf("file size exceeds maximum %d bytes", maxEnvFileSize)
	}

	if bytes.IndexByte(data, 0) >= 0 {
		return "", errEnvFileNulByte
	}

	return string(bytes.TrimRight(data, "\r\n")), nil
}

func matchesConfigEnvKey(t reflect.Type, envKey, prefix string) bool {
	if t == nil || envKey == "" {
		return false
	}

	rem := envKey

	if prefix != "" {
		trimmed, ok := strings.CutPrefix(envKey, prefix+"_")
		if !ok || trimmed == "" {
			return false
		}

		rem = trimmed
	}

	return matchType(t, rem, nil)
}

func matchType(t reflect.Type, rem string, seen map[reflect.Type]bool) bool {
	t = unwrapPointer(t)
	if t == nil {
		return false
	}

	if isScalarLeaf(t) {
		return rem == ""
	}

	switch t.Kind() {
	case reflect.Struct:
		return matchStruct(t, rem, seen)
	case reflect.Slice, reflect.Array:
		return matchSlice(t, rem)
	case reflect.Map:
		return matchMap(t, rem)
	default:
		return false
	}
}

func unwrapPointer(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	return t
}

func isScalarLeaf(t reflect.Type) bool {
	if t == nil {
		return false
	}

	if implementsAny(t,
		reflect.TypeFor[cnfg.ENVUnmarshaler](),
		reflect.TypeFor[encoding.TextUnmarshaler](),
		reflect.TypeFor[encoding.BinaryUnmarshaler](),
	) {
		return true
	}

	if isByteSlice(t) {
		return true
	}

	switch t.Kind() {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64,
		reflect.String:
		return true
	default:
		return false
	}
}

func implementsAny(t reflect.Type, ifaces ...reflect.Type) bool {
	ptr := reflect.PointerTo(t)

	for _, iface := range ifaces {
		if t.Implements(iface) || ptr.Implements(iface) {
			return true
		}
	}

	return false
}

func isByteSlice(t reflect.Type) bool {
	return t.Kind() == reflect.Slice &&
		t.PkgPath() == "" &&
		t.Elem().Kind() == reflect.Uint8 &&
		t.Elem().PkgPath() == ""
}

func matchStruct(t reflect.Type, rem string, seen map[reflect.Type]bool) bool {
	if rem == "" {
		return false
	}

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		tag := parseTagName(field.Tag.Get(envTag))
		if tag == "-" {
			continue
		}

		if tag == "" {
			if matchAnonymousStruct(t, field, rem, seen) {
				return true
			}

			continue
		}

		if matchTaggedField(field.Type, strings.ToUpper(tag), rem) {
			return true
		}
	}

	return false
}

func matchAnonymousStruct(parent reflect.Type, field reflect.StructField, rem string, seen map[reflect.Type]bool) bool {
	if !field.Anonymous {
		return false
	}

	ft := unwrapPointer(field.Type)
	if ft == nil || ft.Kind() != reflect.Struct || isScalarLeaf(ft) || ft == parent || seen[ft] {
		return false
	}

	return matchStruct(ft, rem, copySeen(seen, parent))
}

func matchTaggedField(fieldType reflect.Type, fieldTag, rem string) bool {
	if rem == fieldTag {
		return matchType(fieldType, "", nil)
	}

	sub, ok := strings.CutPrefix(rem, fieldTag+"_")
	if !ok || sub == "" {
		return false
	}

	return matchType(fieldType, sub, nil)
}

func matchSlice(t reflect.Type, rem string) bool {
	if rem == "" {
		return false
	}

	idxStr, rest, hasRest := strings.Cut(rem, "_")
	if !isCanonicalSliceIndex(idxStr) {
		return false
	}

	if !hasRest {
		return matchType(t.Elem(), "", nil)
	}

	if rest == "" {
		return false
	}

	return matchType(t.Elem(), rest, nil)
}

func matchMap(t reflect.Type, rem string) bool {
	if rem == "" {
		return false
	}

	if isScalarLeaf(unwrapPointer(t.Elem())) {
		return true
	}

	// For maps with composite values (e.g. map[string]*SubConfig), a map key
	// may contain underscores, so test every "_" boundary between key and value path.
	for i := 1; i < len(rem)-1; i++ {
		if rem[i] != '_' {
			continue
		}

		if matchType(t.Elem(), rem[i+1:], nil) {
			return true
		}
	}

	return false
}

func parseTagName(tag string) string {
	name, _, _ := strings.Cut(tag, ",")

	return name
}

func isCanonicalSliceIndex(s string) bool {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return false
	}

	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}

	_, err := strconv.Atoi(s)

	return err == nil
}

func copySeen(seen map[reflect.Type]bool, add reflect.Type) map[reflect.Type]bool {
	next := make(map[reflect.Type]bool, len(seen)+1)

	for k, v := range seen {
		next[k] = v
	}

	next[add] = true

	return next
}
