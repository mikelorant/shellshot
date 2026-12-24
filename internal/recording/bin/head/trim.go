package head

import (
	"math"
	"strconv"
	"time"
)

// MetaTrimInKey and MetaTrimOutKey are the ancillary meta chunk keys used to
// persist dedicated recording trim bounds as base-10 non-negative integer
// nanoseconds (matching time.Duration and bin.Event.At), strictly separate
// from SpanHidden spans. A key is omitted when its bound is unset (0).
const (
	MetaTrimInKey  = "shellshot.trim_in_ns"
	MetaTrimOutKey = "shellshot.trim_out_ns"
)

// ParseTrimMeta reads shellshot.trim_in_ns and shellshot.trim_out_ns from meta.
// Absent, empty, zero, negative, malformed, or overflowing values are ignored
// (returned as 0). When both bounds are set and in >= out, both are returned
// as 0.
func ParseTrimMeta(meta map[string]string) (in, out time.Duration) {
	if len(meta) == 0 {
		return 0, 0
	}
	in = parseTrimNS(meta[MetaTrimInKey])
	out = parseTrimNS(meta[MetaTrimOutKey])
	if in > 0 && out > 0 && in >= out {
		return 0, 0
	}
	return in, out
}

// SetTrimMeta writes or deletes MetaTrimInKey and MetaTrimOutKey in meta.
// Positive values are formatted as base-10 integer nanoseconds; zero or
// negative values delete the corresponding key. If meta is nil and neither
// bound is positive, nil is returned.
func SetTrimMeta(meta map[string]string, in, out time.Duration) map[string]string {
	if in > 0 || out > 0 {
		if meta == nil {
			meta = make(map[string]string, 2)
		}
	} else if meta == nil {
		return nil
	}
	if in > 0 {
		meta[MetaTrimInKey] = strconv.FormatInt(int64(in), 10)
	} else {
		delete(meta, MetaTrimInKey)
	}
	if out > 0 {
		meta[MetaTrimOutKey] = strconv.FormatInt(int64(out), 10)
	} else {
		delete(meta, MetaTrimOutKey)
	}
	return meta
}

func parseTrimNS(raw string) time.Duration {
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 || v > math.MaxInt64 {
		return 0
	}
	return time.Duration(v)
}
