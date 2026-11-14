package providerutils

import (
	"crypto/rand"
	"encoding/base64"
	"math/big"
	"regexp"
	"sort"
	"strings"

	"github.com/yetone/alma/server-go/ai/provider"
)

const idAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// IDGenerator returns a new id.
type IDGenerator func() string

// CreateIDGenerator mirrors createIdGenerator (size default 16).
func CreateIDGenerator(prefix string, size int) IDGenerator {
	if size <= 0 {
		size = 16
	}
	return func() string {
		b := make([]byte, size)
		n := big.NewInt(int64(len(idAlphabet)))
		for i := range b {
			r, _ := rand.Int(rand.Reader, n)
			b[i] = idAlphabet[r.Int64()]
		}
		if prefix == "" {
			return string(b)
		}
		return prefix + "-" + string(b)
	}
}

// GenerateID is the default 16-char id generator.
var GenerateID IDGenerator = CreateIDGenerator("", 16)

// ConvertBase64ToBytes accepts standard and URL-safe base64.
func ConvertBase64ToBytes(s string) []byte {
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		b, _ = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	}
	return b
}

// ConvertBytesToBase64 encodes with padding.
func ConvertBytesToBase64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// IsURLSupported mirrors isUrlSupported.
func IsURLSupported(mediaType, url string, supported map[string][]*regexp.Regexp) bool {
	url = strings.ToLower(url)
	mediaType = strings.ToLower(mediaType)
	topLevelOnly := !strings.Contains(mediaType, "/")
	keys := make([]string, 0, len(supported))
	for k := range supported {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		mt := strings.ToLower(key)
		prefix := ""
		if mt != "*" && mt != "*/*" {
			prefix = strings.Replace(mt, "*", "", 1)
		}
		if prefix != "" {
			if topLevelOnly {
				if mediaType+"/" != prefix {
					continue
				}
			} else if !strings.HasPrefix(mediaType, prefix) {
				continue
			}
		}
		for _, re := range supported[key] {
			if re.MatchString(url) {
				return true
			}
		}
	}
	return false
}

type signature struct {
	mediaType string
	prefix    []int // -1 = wildcard
}

var imageSignatures = []signature{
	{"image/gif", []int{0x47, 0x49, 0x46}},
	{"image/png", []int{0x89, 0x50, 0x4e, 0x47}},
	{"image/jpeg", []int{0xff, 0xd8}},
	{"image/webp", []int{0x52, 0x49, 0x46, 0x46, -1, -1, -1, -1, 0x57, 0x45, 0x42, 0x50}},
	{"image/bmp", []int{0x42, 0x4d}},
	{"image/tiff", []int{0x49, 0x49, 0x2a, 0x00}},
	{"image/tiff", []int{0x4d, 0x4d, 0x00, 0x2a}},
	{"image/avif", []int{0x00, 0x00, 0x00, 0x20, 0x66, 0x74, 0x79, 0x70, 0x61, 0x76, 0x69, 0x66}},
	{"image/heic", []int{0x00, 0x00, 0x00, 0x20, 0x66, 0x74, 0x79, 0x70, 0x68, 0x65, 0x69, 0x63}},
}

var documentSignatures = []signature{{"application/pdf", []int{0x25, 0x50, 0x44, 0x46}}}

var audioSignatures = []signature{
	{"audio/mpeg", []int{0xff, 0xfb}}, {"audio/mpeg", []int{0xff, 0xfa}}, {"audio/mpeg", []int{0xff, 0xf3}},
	{"audio/mpeg", []int{0xff, 0xf2}}, {"audio/mpeg", []int{0xff, 0xe3}}, {"audio/mpeg", []int{0xff, 0xe2}},
	{"audio/wav", []int{0x52, 0x49, 0x46, 0x46, -1, -1, -1, -1, 0x57, 0x41, 0x56, 0x45}},
	{"audio/ogg", []int{0x4f, 0x67, 0x67, 0x53}},
	{"audio/flac", []int{0x66, 0x4c, 0x61, 0x43}},
	{"audio/aac", []int{0x40, 0x15, 0x00, 0x00}},
	{"audio/mp4", []int{0x66, 0x74, 0x79, 0x70}},
	{"audio/webm", []int{0x1a, 0x45, 0xdf, 0xa3}},
}

var videoSignatures = []signature{
	{"video/mp4", []int{0x00, 0x00, 0x00, -1, 0x66, 0x74, 0x79, 0x70}},
	{"video/webm", []int{0x1a, 0x45, 0xdf, 0xa3}},
	{"video/quicktime", []int{0x00, 0x00, 0x00, 0x14, 0x66, 0x74, 0x79, 0x70, 0x71, 0x74}},
	{"video/x-msvideo", []int{0x52, 0x49, 0x46, 0x46}},
}

// DetectMediaType mirrors detectMediaType for bytes. topLevel "" checks all.
func DetectMediaType(data []byte, topLevel string) string {
	var sigs []signature
	switch topLevel {
	case "":
		sigs = append(append(append(append([]signature{}, imageSignatures...), documentSignatures...), audioSignatures...), videoSignatures...)
	case "image":
		sigs = imageSignatures
	case "audio":
		sigs = audioSignatures
	case "video":
		sigs = videoSignatures
	case "application":
		sigs = documentSignatures
	default:
		return ""
	}
	if len(data) > 10 && data[0] == 0x49 && data[1] == 0x44 && data[2] == 0x33 {
		size := int(data[6]&0x7f)<<21 | int(data[7]&0x7f)<<14 | int(data[8]&0x7f)<<7 | int(data[9]&0x7f)
		if size+10 <= len(data) {
			data = data[size+10:]
		} else {
			data = nil
		}
	}
	for _, s := range sigs {
		if len(data) < len(s.prefix) {
			continue
		}
		ok := true
		for i, b := range s.prefix {
			if b >= 0 && int(data[i]) != b {
				ok = false
				break
			}
		}
		if ok {
			return s.mediaType
		}
	}
	return ""
}

// DetectMediaTypeBase64 detects from base64 data (first 24 chars, like JS).
func DetectMediaTypeBase64(b64, topLevel string) string {
	if strings.HasPrefix(b64, "SUQz") {
		return DetectMediaType(ConvertBase64ToBytes(b64), topLevel)
	}
	head := b64
	if len(head) > 24 {
		head = head[:24]
	}
	return DetectMediaType(ConvertBase64ToBytes(head), topLevel)
}

// TopLevelMediaType returns the part before '/'.
func TopLevelMediaType(mt string) string {
	if i := strings.IndexByte(mt, '/'); i >= 0 {
		return mt[:i]
	}
	return mt
}

// IsFullMediaType reports type/subtype with a concrete subtype.
func IsFullMediaType(mt string) bool {
	i := strings.IndexByte(mt, '/')
	if i < 0 {
		return false
	}
	sub := mt[i+1:]
	return sub != "" && sub != "*"
}

// ResolveFullMediaType mirrors resolveFullMediaType for a file part.
func ResolveFullMediaType(p provider.Part) (string, error) {
	if IsFullMediaType(p.MediaType) {
		return p.MediaType, nil
	}
	if p.Data.Type == "data" {
		if d := DetectMediaTypeBase64(p.Data.Data, TopLevelMediaType(p.MediaType)); d != "" {
			return d, nil
		}
		return "", provider.NewUnsupportedFunctionalityError(`file of media type "`+p.MediaType+`" must specify subtype since it could not be auto-detected`, "")
	}
	return "", provider.NewUnsupportedFunctionalityError(`file of media type "`+p.MediaType+`" must specify subtype since it is not passed as inline bytes`, "")
}

// ResolveProviderReference returns reference[provider] or an error.
func ResolveProviderReference(ref map[string]string, providerName string) (string, error) {
	if id, ok := ref[providerName]; ok {
		return id, nil
	}
	return "", provider.NewError("AI_NoSuchProviderReferenceError", "No provider reference found for provider '"+providerName+"'.", nil)
}

// IsCustomReasoning reports reasoning set to something other than
// provider-default.
func IsCustomReasoning(r string) bool { return r != "" && r != "provider-default" }

// MapReasoningToProviderEffort mirrors mapReasoningToProviderEffort.
func MapReasoningToProviderEffort(reasoning string, effortMap map[string]string, warnings *[]provider.Warning) string {
	mapped, ok := effortMap[reasoning]
	if !ok {
		*warnings = append(*warnings, provider.Warning{Type: "unsupported", Feature: "reasoning", Details: `reasoning "` + reasoning + `" is not supported by this model.`})
		return ""
	}
	if mapped != reasoning {
		*warnings = append(*warnings, provider.Warning{Type: "compatibility", Feature: "reasoning", Details: `reasoning "` + reasoning + `" is not directly supported by this model. mapped to effort "` + mapped + `".`})
	}
	return mapped
}

var defaultBudgetPercentages = map[string]float64{"minimal": 0.02, "low": 0.1, "medium": 0.3, "high": 0.6, "xhigh": 0.9}

// MapReasoningToProviderBudget mirrors mapReasoningToProviderBudget.
// Returns (budget, ok).
func MapReasoningToProviderBudget(reasoning string, maxOutputTokens, maxReasoningBudget, minReasoningBudget int, pcts map[string]float64, warnings *[]provider.Warning) (int, bool) {
	if minReasoningBudget == 0 {
		minReasoningBudget = 1024
	}
	if pcts == nil {
		pcts = defaultBudgetPercentages
	}
	pct, ok := pcts[reasoning]
	if !ok {
		*warnings = append(*warnings, provider.Warning{Type: "unsupported", Feature: "reasoning", Details: `reasoning "` + reasoning + `" is not supported by this model.`})
		return 0, false
	}
	v := jsRound(float64(maxOutputTokens) * pct)
	if v < minReasoningBudget {
		v = minReasoningBudget
	}
	if v > maxReasoningBudget {
		v = maxReasoningBudget
	}
	return v, true
}

func jsRound(f float64) int {
	// Math.round rounds .5 toward +Infinity.
	i := int(f)
	if f-float64(i) >= 0.5 {
		return i + 1
	}
	if f < 0 && float64(i)-f > 0.5 {
		return i - 1
	}
	return i
}
