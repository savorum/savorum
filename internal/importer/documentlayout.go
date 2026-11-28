package importer

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	layoutMergeGap    = 0.7
	layoutColGap      = 0.8
	layoutMinColLines = 2
	layoutMinYCut     = 0.25
	layoutBandGap     = 2.0
	layoutHeaderGap   = 1.8
	layoutCrossShare  = 0.1
	paragraphLeading  = 1.6
	minimumWordConf   = 30
)

type layoutWord struct {
	minX, minY, maxX, maxY float64
	text                   string
	conf                   float64
}

type layoutLine struct {
	minX, minY, maxX, maxY float64
	text                   string
}

func documentPageText(words []layoutWord) string {
	return documentPageTextForLanguage(words, "")
}

func documentPageTextForLanguage(words []layoutWord, lang string) string {
	kept := make([]layoutWord, 0, len(words))
	for _, w := range words {
		if strings.TrimSpace(w.text) != "" {
			kept = append(kept, w)
		}
	}

	if len(kept) == 0 {
		return ""
	}

	vertical := isCJKOCRLanguage(lang) && isVerticalLayout(kept)
	rtl := isRTLOCRLanguage(lang)
	frame := make([]layoutLine, len(kept))

	for i, w := range kept {
		frame[i] = toLayoutFrame(w, rtl, vertical)
	}

	return strings.Join(orderLayoutFrame(frame, vertical), "\n")
}

func orderLayoutFrame(frame []layoutLine, vertical bool) []string {
	if len(frame) == 0 {
		return nil
	}

	h := medianLayoutHeight(frame)
	// Split a narrow-gutter two-page spread before row merging can glue facing
	// lines across the crease.
	if !vertical {
		if left, right, ok := splitNarrowSpread(frame, h); ok {
			return append(orderLayoutFrame(left, false), orderLayoutFrame(right, false)...)
		}
	}

	lines := frame
	if !vertical {
		lines = mergeLayoutRows(frame, h)
		h = medianLayoutHeight(lines)
	}

	return xycutLayout(lines, h, vertical)
}

func groupLayoutLines(words []layoutWord) []layoutLine {
	if len(words) == 0 {
		return nil
	}

	frame := make([]layoutLine, len(words))
	for i, w := range words {
		frame[i] = layoutLine{minX: w.minX, minY: w.minY, maxX: w.maxX, maxY: w.maxY, text: w.text}
	}

	return mergeLayoutRows(frame, medianLayoutHeight(frame))
}

func toLayoutFrame(w layoutWord, rtl, vertical bool) layoutLine {
	switch {
	case vertical:
		return layoutLine{minX: w.minY, minY: -w.maxX, maxX: w.maxY, maxY: -w.minX, text: w.text}
	case rtl:
		return layoutLine{minX: -w.maxX, minY: w.minY, maxX: -w.minX, maxY: w.maxY, text: w.text}
	default:
		return layoutLine{minX: w.minX, minY: w.minY, maxX: w.maxX, maxY: w.maxY, text: w.text}
	}
}

func isVerticalLayout(words []layoutWord) bool {
	tall, total := 0, 0

	for _, w := range words {
		n := len([]rune(w.text))
		total += n

		if w.maxY-w.minY > 1.5*(w.maxX-w.minX) {
			tall += n
		}
	}

	return float64(tall) > 0.5*float64(total)
}

func medianLayoutHeight(lines []layoutLine) float64 {
	hs := make([]float64, len(lines))
	for i, l := range lines {
		hs[i] = l.maxY - l.minY
	}

	sort.Float64s(hs)

	return math.Max(hs[len(hs)/2], 1)
}

func layoutOverlapY(a, b layoutLine) float64 {
	return math.Min(a.maxY, b.maxY) - math.Max(a.minY, b.minY)
}
func layoutCenterY(l layoutLine) float64 { return (l.minY + l.maxY) / 2 }

func mergeLayoutRows(items []layoutLine, h float64) []layoutLine {
	sorted := append([]layoutLine(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].minX != sorted[j].minX {
			return sorted[i].minX < sorted[j].minX
		}

		return sorted[i].minY < sorted[j].minY
	})

	var lines []layoutLine

	for _, it := range sorted {
		best := -1
		bestGap := 0.0

		for i, l := range lines {
			gap := it.minX - l.maxX
			if layoutOverlapY(l, it) > 0.5*math.Min(l.maxY-l.minY, it.maxY-it.minY) && gap >= -0.5*h && gap <= layoutMergeGap*h {
				if best < 0 || gap < bestGap {
					best, bestGap = i, gap
				}
			}
		}

		if best >= 0 {
			l := &lines[best]
			l.minX, l.minY = math.Min(l.minX, it.minX), math.Min(l.minY, it.minY)
			l.maxX, l.maxY = math.Max(l.maxX, it.maxX), math.Max(l.maxY, it.maxY)
			l.text += " " + it.text
		} else {
			lines = append(lines, it)
		}
	}

	return lines
}

func splitNarrowSpread(lines []layoutLine, h float64) ([]layoutLine, []layoutLine, bool) {
	if len(lines) < 20 {
		return nil, nil, false
	}

	minX, maxX := lines[0].minX, lines[0].maxX
	for _, l := range lines[1:] {
		minX, maxX = math.Min(minX, l.minX), math.Max(maxX, l.maxX)
	}

	width := maxX - minX
	if width <= 0 {
		return nil, nil, false
	}

	var bestLeft, bestRight []layoutLine

	bestGap := 0.0

	for _, l := range lines {
		c := l.maxX
		if c < minX+0.2*width || c > minX+0.8*width {
			continue
		}

		left, right, gap, ok := evalSpreadSplit(lines, c, width, h)
		if ok && gap > bestGap {
			bestGap, bestLeft, bestRight = gap, left, right
		}
	}

	return bestLeft, bestRight, bestGap > 0
}

func evalSpreadSplit(lines []layoutLine, c, width, h float64) ([]layoutLine, []layoutLine, float64, bool) {
	var left, right []layoutLine

	lMin, lMax := math.Inf(1), math.Inf(-1)
	rMin, rMax := math.Inf(1), math.Inf(-1)

	for _, m := range lines {
		switch {
		case m.maxX <= c:
			left = append(left, m)
			lMin, lMax = math.Min(lMin, m.minX), math.Max(lMax, m.maxX)
		case m.minX >= c:
			right = append(right, m)
			rMin, rMax = math.Min(rMin, m.minX), math.Max(rMax, m.maxX)
		default:
			return nil, nil, 0, false
		}
	}

	if len(left) < 10 || len(right) < 10 {
		return nil, nil, 0, false
	}

	gap := rMin - lMax
	if gap < 0.05*h || gap >= layoutColGap*h || lMax-lMin < 0.25*width || rMax-rMin < 0.25*width {
		return nil, nil, 0, false
	}

	if !layoutVerticalOverlap(left, right) || isLayoutKVTable(left, right, h) {
		return nil, nil, 0, false
	}

	// Require multi-word line boxes on both sides so word-level PDF/TSV inputs
	// are not split across an inter-word space before row merging.
	if medianLayoutWidth(left) < 5*h || medianLayoutWidth(right) < 5*h {
		return nil, nil, 0, false
	}

	return left, right, gap, true
}

func xycutLayout(lines []layoutLine, h float64, vertical bool) []string {
	if len(lines) <= 1 {
		return formatLayoutColumn(lines)
	}

	if !vertical {
		if top, bot, ok := splitHeaderBand(lines, h); ok {
			return append(xycutLayout(top, h, false), xycutLayout(bot, h, false)...)
		}
	}

	a, b, ok := findLayoutGutter(lines, h, 0)
	if !ok {
		a, b, ok = findLayoutGutter(lines, h, max(2, int(layoutCrossShare*float64(len(lines)))))
	}

	if ok {
		return orderAroundLayoutGutter(lines, a, b, h, vertical)
	}

	if top, bot, ok := splitWidestBand(lines, h, layoutBandGap); ok {
		a := xycutLayout(top, h, vertical)
		b := xycutLayout(bot, h, vertical)

		if len(a) > 0 && len(b) > 0 {
			return append(append(a, ""), b...)
		}

		return append(a, b...)
	}

	return formatLayoutColumn(orderLayoutRows(lines))
}

func orderAroundLayoutGutter(lines []layoutLine, a, b, h float64, vertical bool) []string {
	left, right, cross := splitLayoutAt(a, b, lines)
	sort.SliceStable(cross, func(i, j int) bool { return layoutCenterY(cross[i]) < layoutCenterY(cross[j]) })

	bounds := make([]float64, 0, len(cross)+2)
	bounds = append(bounds, math.Inf(-1))

	for _, c := range cross {
		bounds = append(bounds, layoutCenterY(c))
	}

	bounds = append(bounds, math.Inf(1))

	var out []string

	for k := 0; k+1 < len(bounds); k++ {
		out = append(out, xycutLayout(linesWithinY(left, bounds[k], bounds[k+1]), h, vertical)...)
		out = append(out, xycutLayout(linesWithinY(right, bounds[k], bounds[k+1]), h, vertical)...)

		if k < len(cross) {
			out = append(out, cross[k].text)
		}
	}

	return out
}

func findLayoutGutter(lines []layoutLine, h float64, allowed int) (float64, float64, bool) {
	if len(lines) < 2*layoutMinColLines {
		return 0, 0, false
	}

	type edge struct {
		x float64
		d int
	}

	edges := make([]edge, 0, 2*len(lines))
	for _, l := range lines {
		edges = append(edges, edge{l.minX, 1}, edge{l.maxX, -1})
	}

	sort.Slice(edges, func(i, j int) bool {
		if edges[i].x != edges[j].x {
			return edges[i].x < edges[j].x
		}

		return edges[i].d < edges[j].d
	})

	var (
		bestW, bestA, bestB float64
		runStart            float64
		inRun               bool
		cov                 int
	)

	prev := edges[0].x
	for i := 0; i < len(edges); {
		x := edges[i].x
		if x > prev {
			if cov <= allowed && prev > edges[0].x {
				if !inRun {
					runStart, inRun = prev, true
				}
			} else if inRun {
				if prev-runStart > bestW && validLayoutGutter(lines, runStart, prev, h) {
					bestW, bestA, bestB = prev-runStart, runStart, prev
				}

				inRun = false
			}
		}

		for i < len(edges) && edges[i].x == x {
			cov += edges[i].d
			i++
		}

		prev = x
	}

	return bestA, bestB, bestW > 0
}

func validLayoutGutter(lines []layoutLine, a, b, h float64) bool {
	if b-a < layoutColGap*h {
		return false
	}

	left, right, _ := splitLayoutAt(a, b, lines)

	return len(left) >= layoutMinColLines && len(right) >= layoutMinColLines &&
		layoutVerticalOverlap(left, right) && !isLayoutKVTable(left, right, h)
}

func splitLayoutAt(a, b float64, lines []layoutLine) ([]layoutLine, []layoutLine, []layoutLine) {
	mid := (a + b) / 2

	var left, right, cross []layoutLine

	for _, l := range lines {
		switch {
		case l.minX < a && l.maxX > b:
			cross = append(cross, l)
		case (l.minX+l.maxX)/2 < mid:
			left = append(left, l)
		default:
			right = append(right, l)
		}
	}

	return left, right, cross
}

func linesWithinY(lines []layoutLine, lo, hi float64) []layoutLine {
	var out []layoutLine

	for _, l := range lines {
		if c := layoutCenterY(l); lo <= c && c < hi {
			out = append(out, l)
		}
	}

	return out
}

func layoutVerticalOverlap(left, right []layoutLine) bool {
	if len(left) == 0 || len(right) == 0 {
		return false
	}

	l0, l1 := left[0].minY, left[0].maxY
	for _, l := range left[1:] {
		l0, l1 = math.Min(l0, l.minY), math.Max(l1, l.maxY)
	}

	r0, r1 := right[0].minY, right[0].maxY
	for _, r := range right[1:] {
		r0, r1 = math.Min(r0, r.minY), math.Max(r1, r.maxY)
	}

	return math.Min(l1, r1)-math.Max(l0, r0) > 0
}

// isLayoutKVTable prevents narrow aligned label-and-amount columns from being
// split vertically into separate blocks.
func isLayoutKVTable(left, right []layoutLine, h float64) bool {
	if len(left) < 3 || len(right) < 3 || alignedRowShare(left, right) < 0.7 || alignedRowShare(right, left) < 0.7 {
		return false
	}

	ld, rd := digitLineShare(left), digitLineShare(right)
	lw, rw := medianLayoutWidth(left), medianLayoutWidth(right)

	return (ld >= 0.7 && rd <= 0.3 && lw <= 6*h && rw <= 12*h) || (rd >= 0.7 && ld <= 0.3 && rw <= 6*h && lw <= 12*h)
}

func alignedRowShare(a, b []layoutLine) float64 {
	hits := 0

	for _, x := range a {
		for _, y := range b {
			if layoutOverlapY(x, y) > 0.5*math.Min(x.maxY-x.minY, y.maxY-y.minY) {
				hits++

				break
			}
		}
	}

	return float64(hits) / float64(max(len(a), 1))
}

func digitLineShare(lines []layoutLine) float64 {
	n := 0

	for _, l := range lines {
		if strings.ContainsAny(l.text, "0123456789½¼¾⅓⅔⅛⅜⅝⅞") {
			n++
		}
	}

	return float64(n) / float64(max(len(lines), 1))
}

func medianLayoutWidth(lines []layoutLine) float64 {
	ws := make([]float64, len(lines))
	for i, l := range lines {
		ws[i] = l.maxX - l.minX
	}

	sort.Float64s(ws)

	return ws[len(ws)/2]
}

func splitHeaderBand(lines []layoutLine, h float64) ([]layoutLine, []layoutLine, bool) {
	rows, gaps := layoutRowGroups(lines, layoutMinYCut*h)
	bestK := -1

	for k, g := range gaps {
		if g < layoutHeaderGap*h {
			continue
		}

		top, bot := splitRowGroups(rows, k)
		_, _, topG := findLayoutGutter(top, h, 0)
		_, _, botG := findLayoutGutter(bot, h, 0)

		if topG != botG && (bestK < 0 || g > gaps[bestK]) {
			bestK = k
		}
	}

	if bestK < 0 {
		return nil, nil, false
	}

	top, bot := splitRowGroups(rows, bestK)

	return top, bot, true
}

func splitWidestBand(lines []layoutLine, h, minRatio float64) ([]layoutLine, []layoutLine, bool) {
	rows, gaps := layoutRowGroups(lines, layoutMinYCut*h)
	if len(gaps) == 0 {
		return nil, nil, false
	}

	k := 0
	for i := range gaps {
		if gaps[i] > gaps[k] {
			k = i
		}
	}

	if gaps[k] < minRatio*h {
		return nil, nil, false
	}

	top, bot := splitRowGroups(rows, k)

	return top, bot, true
}

func layoutRowGroups(lines []layoutLine, minGap float64) ([][]layoutLine, []float64) {
	sorted := append([]layoutLine(nil), lines...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].minY != sorted[j].minY {
			return sorted[i].minY < sorted[j].minY
		}

		return sorted[i].maxY < sorted[j].maxY
	})

	groups := [][]layoutLine{{sorted[0]}}

	var gaps []float64

	end := sorted[0].maxY
	for _, l := range sorted[1:] {
		if l.minY-end >= minGap {
			gaps = append(gaps, l.minY-end)
			groups = append(groups, []layoutLine{l})
		} else {
			groups[len(groups)-1] = append(groups[len(groups)-1], l)
		}

		end = math.Max(end, l.maxY)
	}

	return groups, gaps
}

func splitRowGroups(rows [][]layoutLine, k int) ([]layoutLine, []layoutLine) {
	var top, bot []layoutLine

	for i, g := range rows {
		if i <= k {
			top = append(top, g...)
		} else {
			bot = append(bot, g...)
		}
	}

	return top, bot
}

func orderLayoutRows(lines []layoutLine) []layoutLine {
	sorted := append([]layoutLine(nil), lines...)
	sort.SliceStable(sorted, func(i, j int) bool { return layoutCenterY(sorted[i]) < layoutCenterY(sorted[j]) })

	type row struct {
		bounds layoutLine
		lines  []layoutLine
	}

	var rows []*row

	for _, l := range sorted {
		placed := false

		for _, r := range rows {
			if canShareLayoutRow(r.lines, r.bounds, l) {
				r.lines = append(r.lines, l)
				placed = true

				break
			}
		}

		if !placed {
			rows = append(rows, &row{bounds: l, lines: []layoutLine{l}})
		}
	}

	out := make([]layoutLine, 0, len(lines))
	for _, r := range rows {
		sort.SliceStable(r.lines, func(i, j int) bool { return r.lines[i].minX < r.lines[j].minX })
		out = append(out, r.lines...)
	}

	return out
}

func canShareLayoutRow(existing []layoutLine, bounds, candidate layoutLine) bool {
	for _, m := range existing {
		if m.maxX > candidate.minX && candidate.maxX > m.minX {
			return false
		}
	}

	return layoutOverlapY(bounds, candidate) > 0.5*math.Min(bounds.maxY-bounds.minY, candidate.maxY-candidate.minY)
}

func formatLayoutColumn(lines []layoutLine) []string {
	if len(lines) == 0 {
		return nil
	}

	leading := medianLayoutLeading(lines)
	texts := make([]string, 0, len(lines))

	for i, l := range lines {
		if i > 0 && leading > 0 && l.minY-lines[i-1].minY > paragraphLeading*leading {
			texts = append(texts, "")
		}

		texts = append(texts, l.text)
	}

	return texts
}

func medianLayoutLeading(lines []layoutLine) float64 {
	steps := make([]float64, 0, len(lines))
	for i := 1; i < len(lines); i++ {
		if step := lines[i].minY - lines[i-1].minY; step > 0 {
			steps = append(steps, step)
		}
	}

	if len(steps) == 0 {
		return 0
	}

	sort.Float64s(steps)

	return steps[len(steps)/2]
}

type pdfBBoxDocument struct {
	Pages []struct {
		Flows []struct {
			Blocks []struct {
				Lines []struct {
					Words []struct {
						MinX float64 `xml:"xMin,attr"`
						MinY float64 `xml:"yMin,attr"`
						MaxX float64 `xml:"xMax,attr"`
						MaxY float64 `xml:"yMax,attr"`
						Text string  `xml:",chardata"`
					} `xml:"word"`
				} `xml:"line"`
			} `xml:"block"`
		} `xml:"flow"`
	} `xml:"body>doc>page"`
}

func pdfLayoutPages(data []byte) ([][]layoutWord, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	decoder.Strict = false
	decoder.AutoClose = xml.HTMLAutoClose
	decoder.Entity = xml.HTMLEntity

	var document pdfBBoxDocument
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("read PDF page geometry: %w", err)
	}

	pages := make([][]layoutWord, 0, len(document.Pages))
	for _, page := range document.Pages {
		var words []layoutWord

		for _, flow := range page.Flows {
			for _, block := range flow.Blocks {
				for _, line := range block.Lines {
					for _, word := range line.Words {
						if text := strings.TrimSpace(word.Text); text != "" {
							words = append(words, layoutWord{
								minX: word.MinX, minY: word.MinY,
								maxX: word.MaxX, maxY: word.MaxY,
								text: text,
							})
						}
					}
				}
			}
		}

		pages = append(pages, words)
	}

	return pages, nil
}

func tesseractLayoutWords(data []byte) []layoutWord {
	return parseTesseractTSV(data, false)
}

func tesseractLayoutLines(data []byte) []layoutWord {
	return parseTesseractTSV(data, true)
}

func parseTesseractTSV(data []byte, groupLines bool) []layoutWord {
	type lineKey struct{ block, par, line string }

	var (
		words []layoutWord
		order []lineKey
	)

	groups := map[lineKey][]layoutWord{}

	for index, row := range strings.Split(string(data), "\n") {
		fields := strings.Split(strings.TrimRight(row, "\r"), "\t")
		if index == 0 || len(fields) < 12 || fields[0] != "5" {
			continue
		}

		text := strings.TrimSpace(strings.Join(fields[11:], "\t"))
		if text == "" {
			continue
		}

		confidence, err := strconv.ParseFloat(fields[10], 64)
		if err != nil || !keepTesseractWord(text, confidence) {
			continue
		}

		numbers, err := parseWordBox(fields[6:10])
		if err != nil {
			continue
		}

		word := layoutWord{
			minX: numbers[0], minY: numbers[1],
			maxX: numbers[0] + numbers[2], maxY: numbers[1] + numbers[3],
			text: text,
			conf: confidence / 100.0,
		}
		if !groupLines {
			words = append(words, word)
			continue
		}

		key := lineKey{fields[2], fields[3], fields[4]}
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}

		groups[key] = append(groups[key], word)
	}

	if !groupLines {
		return words
	}

	out := make([]layoutWord, 0, len(order))
	for _, key := range order {
		out = append(out, mergeWordGroup(groups[key]))
	}

	return out
}

// keepTesseractWord drops low-confidence ASCII speckle while preserving
// non-ASCII script words whose LSTM confidence margins can score near zero.
func keepTesseractWord(text string, confidence float64) bool {
	if confidence >= minimumWordConf {
		return true
	}

	if confidence < 0 {
		return false
	}

	for _, r := range text {
		if (r > unicode.MaxASCII && unicode.IsLetter(r)) || unicode.IsDigit(r) {
			return true
		}
	}

	return false
}

func mergeWordGroup(group []layoutWord) layoutWord {
	merged := group[0]
	parts := make([]string, len(group))
	parts[0] = group[0].text
	confSum := group[0].conf

	for i, w := range group[1:] {
		merged.minX, merged.minY = math.Min(merged.minX, w.minX), math.Min(merged.minY, w.minY)
		merged.maxX, merged.maxY = math.Max(merged.maxX, w.maxX), math.Max(merged.maxY, w.maxY)
		parts[i+1] = w.text
		confSum += w.conf
	}

	merged.text = strings.Join(parts, " ")
	merged.conf = confSum / float64(len(group))

	return merged
}

type paddleRawBox struct {
	Text  string     `json:"text"`
	Box   [4]float64 `json:"box"`
	Score float64    `json:"score"`
}

func paddleLayoutWords(data []byte) ([]layoutWord, error) {
	var raw []paddleRawBox
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("read PaddleOCR geometry: %w", err)
	}

	return boxesToLayoutWords(raw), nil
}

func paddleLayoutPages(data []byte) ([][]layoutWord, error) {
	var pages [][]paddleRawBox
	if err := json.Unmarshal(data, &pages); err != nil {
		return nil, fmt.Errorf("read PaddleOCR batch geometry: %w", err)
	}

	out := make([][]layoutWord, len(pages))
	for i, page := range pages {
		out[i] = boxesToLayoutWords(page)
	}

	return out, nil
}

func boxesToLayoutWords(raw []paddleRawBox) []layoutWord {
	words := make([]layoutWord, 0, len(raw))
	for _, item := range raw {
		if text := strings.TrimSpace(item.Text); text != "" {
			conf := item.Score
			if conf <= 0 {
				conf = -1
			}

			words = append(words, layoutWord{
				minX: item.Box[0], minY: item.Box[1],
				maxX: item.Box[2], maxY: item.Box[3],
				text: text,
				conf: conf,
			})
		}
	}

	return words
}

const (
	lowOCRConfidenceThreshold = 0.65
	minConfidentOCRRunes      = 20
)

func isLowOCRConfidence(words []layoutWord, text string) bool {
	if len([]rune(strings.TrimSpace(text))) < minConfidentOCRRunes {
		return true
	}

	var (
		sum   float64
		count int
	)

	for _, w := range words {
		if w.conf >= 0 {
			sum += w.conf
			count++
		}
	}

	return count > 0 && sum/float64(count) < lowOCRConfidenceThreshold
}

func parseWordBox(fields []string) ([4]float64, error) {
	var numbers [4]float64

	for index, field := range fields {
		value, err := strconv.ParseFloat(field, 64)
		if err != nil {
			return numbers, fmt.Errorf("read word geometry %q: %w", field, err)
		}

		numbers[index] = value
	}

	return numbers, nil
}
