package provider

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"local/lecturewave/internal/lecture"
)

// All direct providers receive the same locally extracted mono MP3, with
// no source file name, course name or local metadata.
func DirectRequest(ctx context.Context, s Service, audio []byte, terms []string) (*http.Request, error) {
	if err := s.ValidateTerms(terms); err != nil {
		return nil, err
	}
	switch s.Provider {
	case Tencent:
		return tencentRequest(ctx, s, audio, terms, time.Now())
	case Azure:
		definition := map[string]any{"locales": []string{}}
		if len(terms) > 0 {
			definition["phraseList"] = map[string]any{"phrases": terms}
		}
		req, err := multipartAudio(ctx, s.Base+"/speechtotext/transcriptions:transcribe?api-version=2025-10-15", bytes.NewReader(audio), int64(len(audio)), "audio", "lecture.mp3", [][2]string{{"definition", MustJSON(definition)}})
		if err != nil {
			return nil, err
		}
		req.Header.Set("Ocp-Apim-Subscription-Key", s.Key)
		return req, nil
	case Deepgram:
		query := url.Values{"model": {s.Model}, "language": {"multi"}, "smart_format": {"true"}, "utterances": {"true"}, "redact_usage": {"true"}}
		for _, term := range terms {
			query.Add("keyterm", term)
		}
		req, err := http.NewRequestWithContext(ctx, "POST", s.Base+"/listen?"+query.Encode(), bytes.NewReader(audio))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "audio/mpeg")
		req.Header.Set("Authorization", "Token "+s.Key)
		return req, nil
	case OpenAI, Groq, SiliconFlow, Compatible:
		fields := [][2]string{{"model", s.Model}}
		add := func(name, value string) { fields = append(fields, [2]string{name, value}) }
		switch {
		case s.Provider == Groq, s.Provider == OpenAI && s.Model == "whisper-1", s.Provider == Compatible && s.Whisper:
			add("response_format", "verbose_json")
		case s.Provider == OpenAI && s.Model == "gpt-4o-transcribe-diarize":
			add("response_format", "diarized_json")
			add("chunking_strategy", "auto")
		}
		if len(terms) > 0 && s.SendsTerms() {
			if s.Provider == OpenAI && s.Model == "gpt-transcribe" {
				for _, term := range terms {
					add("keywords[]", term)
				}
			} else {
				add("prompt", strings.Join(terms, "、"))
			}
		}
		req, err := multipartAudio(ctx, s.Base+"/audio/transcriptions", bytes.NewReader(audio), int64(len(audio)), "file", "lecture.mp3", fields)
		if err != nil {
			return nil, err
		}
		if s.Key != "" {
			req.Header.Set("Authorization", "Bearer "+s.Key)
		}
		return req, nil
	}
	return nil, errors.New("不支持的音频转写服务。")
}

// Missing or malformed timestamps must never turn into a made-up 00:00 cue.
type speechSegment struct {
	Start, End       *float64
	Text, Transcript string
}

func milliseconds(seconds *float64) *int64 {
	if seconds == nil || *seconds < 0 || *seconds > 12*3600 {
		return nil
	}
	return new(int64(math.Round(*seconds * 1000)))
}

func secondsToSegments(parts []speechSegment) []lecture.Segment {
	var segments []lecture.Segment
	for _, part := range parts {
		segments = append(segments, lecture.Segment{Start: milliseconds(part.Start), End: milliseconds(part.End), Text: cmp.Or(part.Text, part.Transcript)})
	}
	return segments
}

func speechResult(text string, segments []lecture.Segment) lecture.Transcript {
	t := lecture.Transcript{Text: strings.TrimSpace(text)}
	var lines []string
	for _, part := range segments {
		part.Text = strings.TrimSpace(part.Text)
		if part.Text == "" {
			continue
		}
		if part.Start == nil || part.End == nil || *part.Start < 0 || *part.End <= *part.Start || *part.End > 12*3600*1000 {
			part.Start, part.End = nil, nil
		}
		t.Segments = append(t.Segments, part)
		lines = append(lines, part.Text)
	}
	if t.Text == "" {
		t.Text = strings.Join(lines, "\n")
	}
	return t
}

func TranscribeDirect(req *http.Request, id string) (lecture.Transcript, error) {
	stage := Name(id) + "转写"
	res, err := HTTPClient.Do(req)
	if err != nil {
		return lecture.Transcript{}, requestFailure(req.Context(), stage, err)
	}
	defer res.Body.Close()
	switch id {
	case Tencent:
		return tencentResult(res)
	case Azure:
		var data struct {
			CombinedPhrases []struct{ Text string }
			Phrases         []struct {
				Text                                     string
				OffsetMilliseconds, DurationMilliseconds *int64
			}
		}
		if err = decodeCloudJSON(res, stage, &data); err != nil {
			return lecture.Transcript{}, err
		}
		if data.CombinedPhrases != nil || data.Phrases != nil {
			var lines []string
			for _, item := range data.CombinedPhrases {
				lines = append(lines, item.Text)
			}
			var parts []lecture.Segment
			for _, item := range data.Phrases {
				var end *int64
				if item.OffsetMilliseconds != nil && item.DurationMilliseconds != nil {
					end = new(*item.OffsetMilliseconds + *item.DurationMilliseconds)
				}
				parts = append(parts, lecture.Segment{Start: item.OffsetMilliseconds, End: end, Text: item.Text})
			}
			return speechResult(strings.Join(lines, "\n"), parts), nil
		}
	case Deepgram:
		var data struct {
			Results struct {
				Channels []struct {
					Alternatives []struct{ Transcript *string }
				}
				Utterances []speechSegment
			}
		}
		if err = decodeCloudJSON(res, stage, &data); err != nil {
			return lecture.Transcript{}, err
		}
		channels := data.Results.Channels
		if len(channels) > 0 && len(channels[0].Alternatives) > 0 && channels[0].Alternatives[0].Transcript != nil {
			return speechResult(*channels[0].Alternatives[0].Transcript, secondsToSegments(data.Results.Utterances)), nil
		}
		if len(data.Results.Utterances) > 0 {
			return speechResult("", secondsToSegments(data.Results.Utterances)), nil
		}
	default:
		var data struct {
			Text     *string
			Segments []speechSegment
		}
		if err = decodeCloudJSON(res, stage, &data); err != nil {
			return lecture.Transcript{}, err
		}
		if data.Text != nil {
			return speechResult(*data.Text, secondsToSegments(data.Segments)), nil
		}
		if len(data.Segments) > 0 {
			return speechResult("", secondsToSegments(data.Segments)), nil
		}
	}
	return lecture.Transcript{}, errors.New(stage + "未返回有效文稿。")
}

const DirectTimeout = 15 * time.Minute
