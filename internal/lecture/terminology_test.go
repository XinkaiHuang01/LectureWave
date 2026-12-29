package lecture

import (
	"maps"
	"slices"
	"testing"
)

func TestOnlyCourseHotwordsProtectTerms(t *testing.T) {
	doc := Transcript{Segments: []Segment{{Text: "观察斜坡信号。"}}}
	edit := []Edit{{ID: new(0), From: "斜坡信号", To: "阶跃信号"}}
	for _, course := range []string{"自动控制原理", "自控原理", "任意课程"} {
		job := Job{Course: course}
		if len(ProtectedTerms(job)) != 0 {
			t.Errorf("%q contributed implicit terms", course)
		}
		if fixes, _ := Reconcile(doc, job, edit); fixes[0] != "观察阶跃信号。" {
			t.Errorf("course alone affected correction: %q, %v", course, fixes)
		}
		job.Terms = []string{"斜坡信号", "X Y"}
		if fixes, _ := Reconcile(doc, job, edit); len(fixes) != 0 {
			t.Errorf("overwrote a protected hotword: %v", fixes)
		}
		if !slices.Equal(job.Terms, []string{"斜坡信号", "X Y"}) {
			t.Fatal("normalization changed the original hotwords")
		}
	}
}

func TestReviewRepeatedTermsRequiresCorroboration(t *testing.T) {
	terms := []GlossaryEntry{{"特征直", "特征值"}}
	for _, tc := range []struct {
		name      string
		original  []string
		protected []string
		want      bool
	}{
		{"one example alone", nil, nil, false},
		{"one original", []string{"特征值。"}, nil, false},
		{"two originals", []string{"找出特征值。", "已知特征值。"}, nil, true},
		{"glossary", nil, []string{"特征值"}, true},
		{"protected phrase", nil, []string{"特征值", "计算特征直"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := Transcript{Segments: []Segment{{Text: "计算特征直。"}, {Text: "计算特征直以后作图。"}}}
			for _, text := range tc.original {
				tr.Segments = append(tr.Segments, Segment{Text: text})
			}
			changes := map[int]string{0: "计算特征值。"}
			ReviewRepeatedTerms(tr, Job{Terms: tc.protected}, terms, nil, changes)
			if got, ok := changes[1]; ok != tc.want || ok && got != "计算特征值以后作图。" {
				t.Fatalf("unexpected propagation: %v", changes)
			}
		})
	}
}

func TestReviewRepeatedTermsKeepsDisputedAndProtectedText(t *testing.T) {
	type pair struct{ from, to string }
	for _, tc := range []pair{{"系数不变", "系数改变"}, {"数量二", "数量三"}, {"正反馈", "负反馈"}, {"甲乙", "甲乙丙"}, {"符号A", "符号B"}} {
		tr := Transcript{Segments: []Segment{{Text: "写出" + tc.from}, {Text: "再次写出" + tc.from}}}
		changes := map[int]string{0: "写出" + tc.to}
		ReviewRepeatedTerms(tr, Job{Terms: []string{tc.to}}, []GlossaryEntry{{tc.from, tc.to}}, nil, changes)
		if len(changes) != 1 {
			t.Errorf("changed mathematical or protected language: %v", changes)
		}
	}
	tr := Transcript{Segments: []Segment{
		{Text: "计算特征直。"}, {Text: "求出极店。"}, {Text: "计算特征直，求出极店。"},
		{Text: "计算特征直。"}, {Text: "求出极店。"}, {Text: "《计算特征直》"},
	}}
	changes := map[int]string{0: "计算特征值。", 1: "求出极点。", 4: "已有更改。"}
	want := maps.Clone(changes)
	job := Job{Terms: []string{"特征值", "极点"}}
	id := 3
	ReviewRepeatedTerms(tr, job, []GlossaryEntry{{"特征直", "特征值"}, {"极店", "极点"}}, []Edit{{ID: &id}}, changes)
	if !maps.Equal(changes, want) {
		t.Fatalf("changed competing, proposed, corrected or quoted text: %+v", changes)
	}
}
