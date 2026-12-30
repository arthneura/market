package payload

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// Violation is why one csv.v1 chunk breaks the rules. The names and the order
// of the checks follow primitives/csv-rules in arthneura-core;
// testdata/cases.tsv is a copy of its cases file and holds both to the same
// answers.
type Violation string

const (
	VEmpty   Violation = "Empty"
	VTooLong Violation = "TooLong"
	VNewline Violation = "Newline"
	VLoneCr  Violation = "LoneCr"
	VNul     Violation = "Nul"
	VUtf8    Violation = "Utf8"
	VHeader  Violation = "Header"
	VColumns Violation = "Columns"
	VCompany Violation = "Company"
	VDomain  Violation = "Domain"
	VEmail   Violation = "Email"
)

// CheckChunk applies the csv.v1 rules to the chunk at index. Chunk 0 is the
// header. It returns "" if the chunk is fine.
func CheckChunk(index int, chunk []byte) Violation {
	switch {
	case len(chunk) == 0:
		return VEmpty
	case len(chunk) > MaxChunkBytes:
		return VTooLong
	case bytes.IndexByte(chunk, '\n') >= 0:
		return VNewline
	case len(chunk) == 1 && chunk[0] == '\r':
		return VLoneCr
	case bytes.IndexByte(chunk, 0) >= 0:
		return VNul
	case !utf8.Valid(chunk):
		return VUtf8
	}
	f := splitFields(chunk)
	if index == 0 {
		if len(f) < 3 || f[0] != "company" || f[1] != "domain" || f[2] != "email" {
			return VHeader
		}
		return ""
	}
	if len(f) < 3 {
		return VColumns
	}
	company, domain, email := f[0], f[1], f[2]
	switch {
	case company == "":
		return VCompany
	case domain == "" || strings.Contains(domain, "://"):
		return VDomain
	case !strings.Contains(email, "@") || strings.HasPrefix(email, "@") || strings.HasSuffix(email, "@"):
		return VEmail
	}
	return ""
}
