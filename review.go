package main

import "strings"

// Some completed tasks have a transcript but no sentence timestamps. Derive
// stable, untimed review segments in memory only. Keep the stored transcript
// and the original TXT/SRT export paths intact, including on older tasks.
func reviewableTranscript(t Transcript) Transcript {
	if len(t.Segments) != 0 || strings.TrimSpace(t.Text) == "" {
		return t
	}
	const limit = 2400 // Same per-batch bound as batchesFor.
	runes := []rune(t.Text)
	for len(runes) > 0 {
		n := min(len(runes), limit)
		if n < len(runes) {
			for i := n - 1; i >= limit/2; i-- {
				if strings.ContainsRune("。！？!?；;\n", runes[i]) {
					n = i + 1
					break
				}
			}
		}
		t.Segments = append(t.Segments, Segment{Text: string(runes[:n])})
		runes = runes[n:]
	}
	return t
}
