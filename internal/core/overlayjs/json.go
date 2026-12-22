package overlayjs

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

func validJSONStringText(s string) bool { return utf8.ValidString(s) }
func validateConfig(raw []byte) error   { return validateJSON(raw, MaxConfigBytes, true) }

// validateJSON uses token decoding, detects duplicate object keys (including
// case aliases) and rejects JSON values which would be silently rounded by
// ECMAScript's Number representation. Wire requests are otherwise ordinary JSON.
func validateJSON(raw []byte, limit int, numberSafety bool) error {
	if len(raw) == 0 || len(raw) > limit || !utf8.Valid(raw) || !json.Valid(raw) || !validSurrogates(raw) {
		return errors.New("invalid JSON")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	count := 0
	if err := walkJSON(d, 0, &count, numberSafety, true); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("extra JSON")
	}
	return nil
}
func walkJSON(d *json.Decoder, depth int, count *int, numberSafety, root bool) error {
	*count++
	if depth > 64 || *count > 100000 {
		return errors.New("JSON structure too complex")
	}
	t, err := d.Token()
	if err != nil {
		return err
	}
	if root && t != json.Delim('{') {
		return errors.New("expected JSON object")
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return err
				}
				k, ok := key.(string)
				if !ok {
					return errors.New("invalid key")
				}
				fold := strings.ToLower(k)
				if seen[fold] {
					return errors.New("duplicate or case-ambiguous JSON key")
				}
				seen[fold] = true
				if err := walkJSON(d, depth+1, count, numberSafety, false); err != nil {
					return err
				}
			}
		case '[':
			for d.More() {
				if err := walkJSON(d, depth+1, count, numberSafety, false); err != nil {
					return err
				}
			}
		default:
			return errors.New("invalid container")
		}
		_, err = d.Token()
		return err
	case json.Number:
		if numberSafety && !safeNumber(x.String()) {
			return errors.New("number cannot be losslessly represented by JavaScript")
		}
	}
	return nil
}
func safeNumber(raw string) bool {
	// Decimal lexemes longer than 128 or astronomically large exponents are
	// refused before big.Rat work, avoiding pathological validator allocations.
	if len(raw) > 128 {
		return false
	}
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		e, err := strconv.Atoi(raw[i+1:])
		if err != nil || e > 400 || e < -400 {
			return false
		}
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return false
	}
	// JavaScript integer operations are only exact in the safe integer range.
	if (f == 0 && math.Signbit(f)) || (math.Trunc(f) == f && math.Abs(f) > 9007199254740991) {
		return false
	}
	canonical := strconv.FormatFloat(f, 'g', -1, 64)
	before, ok := new(big.Rat).SetString(raw)
	if !ok {
		return false
	}
	after, ok := new(big.Rat).SetString(canonical)
	return ok && before.Cmp(after) == 0
}

// Go's encoding/json accepts lone UTF-16 surrogate escapes and replaces them.
// Goja's JSON support has a matching caveat. Reject rather than corrupt.
func validSurrogates(raw []byte) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || raw[i] != '\\' {
			continue
		}
		i++
		if i >= len(raw) {
			return false
		}
		if raw[i] != 'u' {
			continue
		}
		if i+4 >= len(raw) {
			return false
		}
		a, e := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if e != nil {
			return false
		}
		i += 4
		if a >= 0xd800 && a <= 0xdbff {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			b, e := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if e != nil || b < 0xdc00 || b > 0xdfff {
				return false
			}
			i += 6
		} else if a >= 0xdc00 && a <= 0xdfff {
			return false
		}
	}
	return true
}
