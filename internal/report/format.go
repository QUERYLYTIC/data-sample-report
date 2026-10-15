package report

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// Bytes formats a size for people: 1.4 MB, 312 KB.
func Bytes(n int64) string {
	const k = 1024
	switch {
	case n < k:
		return fmt.Sprintf("%d B", n)
	case n < k*k:
		return fmt.Sprintf("%.1f KB", float64(n)/k)
	case n < k*k*k:
		return fmt.Sprintf("%.1f MB", float64(n)/(k*k))
	case n < k*k*k*k:
		return fmt.Sprintf("%.2f GB", float64(n)/(k*k*k))
	}
	return fmt.Sprintf("%.2f TB", float64(n)/(k*k*k*k))
}

// Units formats an amount in its unit: tokens and rows with thousands
// separators, seconds as h:mm:ss.
func Units(v float64, u model.Unit) string {
	if u == model.Seconds {
		return Duration(v)
	}
	return Thousands(int64(v + 0.5))
}

// Duration formats seconds as 1:02:03 or 2:03.
func Duration(s float64) string {
	t := int64(s + 0.5)
	h, m, sec := t/3600, (t/60)%60, t%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%d:%02d", m, sec)
}

// Thousands writes 1234567 as 1,234,567.
func Thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}
