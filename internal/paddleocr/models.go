package paddleocr

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	v6DetModel = "PP-OCRv6_det_small.onnx"
	v6RecModel = "PP-OCRv6_rec_small.onnx"
	v5DetModel = "ch_PP-OCRv5_det_mobile.onnx"

	koreanRecFile = "korean_PP-OCRv5_rec_mobile.onnx"
	eslavRecFile  = "eslav_PP-OCRv5_rec_mobile.onnx"
	greekRecFile  = "el_PP-OCRv5_rec_mobile.onnx"
	thaiRecFile   = "th_PP-OCRv5_rec_mobile.onnx"
)

// ModelSpec pairs a canonical 3-letter language code with its ONNX models.
type ModelSpec struct {
	Code     string
	DetModel string
	RecModel string
}

var v5Recognizers = map[string]string{
	"ell": greekRecFile,
	"kor": koreanRecFile,
	"rus": eslavRecFile,
	"tha": thaiRecFile,
	"ukr": eslavRecFile,
}

var v6Languages = []string{
	"cat", "ces", "chi_sim", "chi_tra", "dan", "deu", "eng", "est", "fin", "fra",
	"hrv", "hun", "ind", "ita", "jpn", "lav", "lit", "nld", "nor", "pol",
	"por", "ron", "slk", "slv", "spa", "swe", "tur", "vie",
}

var languageAliases = map[string]string{
	"ca": "cat", "cs": "ces", "da": "dan", "de": "deu", "el": "ell",
	"en": "eng", "es": "spa", "et": "est", "fi": "fin", "fr": "fra",
	"hr": "hrv", "hu": "hun", "id": "ind", "it": "ita", "ja": "jpn",
	"ko": "kor", "lt": "lit", "lv": "lav", "nb": "nor", "nl": "nld",
	"nn": "nor", "no": "nor", "pl": "pol", "pt": "por", "ro": "ron",
	"ru": "rus", "sk": "slk", "sl": "slv", "sv": "swe", "th": "tha",
	"tr": "tur", "uk": "ukr", "vi": "vie",
	"zh": "chi_sim", "zh-cn": "chi_sim", "zh-hans": "chi_sim", "zh-sg": "chi_sim",
	"zh-hant": "chi_tra", "zh-hk": "chi_tra", "zh-mo": "chi_tra", "zh-tw": "chi_tra",
}

var canonicalSpecs = buildCanonicalSpecs()

func buildCanonicalSpecs() map[string]ModelSpec {
	specs := make(map[string]ModelSpec, len(v6Languages)+len(v5Recognizers))
	for _, code := range v6Languages {
		specs[code] = ModelSpec{Code: code, DetModel: v6DetModel, RecModel: v6RecModel}
	}

	for code, rec := range v5Recognizers {
		specs[code] = ModelSpec{Code: code, DetModel: v5DetModel, RecModel: rec}
	}

	return specs
}

// ResolveModel maps a BCP 47 tag or canonical code to its PaddleOCR model pair.
func ResolveModel(requested string) (ModelSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(requested))
	if key == "" {
		return canonicalSpecs["eng"], true
	}

	if spec, ok := lookupSpec(key); ok {
		return spec, true
	}

	if base, _, ok := strings.Cut(key, "-"); ok {
		return lookupSpec(base)
	}

	return ModelSpec{}, false
}

func lookupSpec(key string) (ModelSpec, bool) {
	if code, ok := languageAliases[key]; ok {
		key = code
	}

	spec, ok := canonicalSpecs[key]

	return spec, ok
}

// AvailableLanguages returns sorted canonical codes whose ONNX models exist in dir.
func AvailableLanguages(dir string) []string {
	if strings.TrimSpace(dir) == "" {
		return nil
	}

	present := map[string]bool{}
	exists := func(name string) bool {
		if ok, cached := present[name]; cached {
			return ok
		}

		info, err := os.Stat(filepath.Join(dir, name))
		ok := err == nil && !info.IsDir()
		present[name] = ok

		return ok
	}

	langs := make([]string, 0, len(canonicalSpecs))
	for code, spec := range canonicalSpecs {
		if exists(spec.DetModel) && exists(spec.RecModel) {
			langs = append(langs, code)
		}
	}

	sort.Strings(langs)

	return langs
}
