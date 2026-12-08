package subtitle

import (
	"math"
	"reflect"
	"testing"
)

func TestApplyContextRulesDropsHallucinationsAndPreservesDialogue(t *testing.T) {
	input := []Segment{
		{StartSec: 0.0, EndSec: 1.5, Text: "Thank you for watching!"},
		{StartSec: 2.0, EndSec: 4.5, Text: "♪♪"},
		{StartSec: 5.0, EndSec: 8.0, Text: "Please remember, thank you for watching the sunrise with me today."},
		{StartSec: 8.5, EndSec: 10.0, Text: "请不吝点赞 订阅 转发 打赏支持明镜与点点栏目"},
		{StartSec: 10.5, EndSec: 12.0, Text: "ご視聴ありがとうございました。"},
		{StartSec: 12.5, EndSec: 14.0, Text: "[Music]"},
	}

	got, report := ApplyContextRules(input, DefaultContextOptions("en"))
	if report.DroppedHallucinations != 5 {
		t.Fatalf("DroppedHallucinations = %d, want 5; got=%#v", report.DroppedHallucinations, got)
	}
	if len(got) != 1 || got[0].Text != "Please remember, thank you for watching the sunrise with me today." {
		t.Fatalf("real multi-clause dialogue must be preserved, got %#v", got)
	}
}

func TestApplyContextRulesCollapsesLoopsNormalizesPunctuationAndIsIdempotent(t *testing.T) {
	input := []Segment{
		{StartSec: 0.0, EndSec: 2.0, Text: "Wait, wait, wait, wait don't go yet!!"},
		{StartSec: 2.5, EndSec: 4.5, Text: "对不起，对不起，对不起，对不起，我真的不知道。。"},
		{StartSec: 5.0, EndSec: 6.5, Text: "What should we do...??"},
		{StartSec: 7.0, EndSec: 8.2, Text: "What should we do...?"},
	}

	once, r1 := ApplyContextRules(input, DefaultContextOptions("auto"))
	if r1.CollapsedLoops == 0 {
		t.Fatalf("expected loops collapsed, got report %+v", r1)
	}
	if len(once) != 3 {
		t.Fatalf("expected consecutive duplicate cue within 2.5s collapsed to 3 cues, got %d: %#v", len(once), once)
	}
	if once[0].Text != "Wait, don't go yet!" {
		t.Fatalf("unexpected English loop/punct output: %q", once[0].Text)
	}
	if once[1].Text != "对不起，我真的不知道。" {
		t.Fatalf("unexpected CJK clause loop/punct output: %q", once[1].Text)
	}
	if once[2].Text != "What should we do...?" || math.Abs(once[2].EndSec-8.2) > 1e-6 {
		t.Fatalf("unexpected merged duplicate cue or ellipsis handling: %#v", once[2])
	}

	twice, r2 := ApplyContextRules(once, DefaultContextOptions("auto"))
	if !reflect.DeepEqual(once, twice) {
		t.Fatalf("ApplyContextRules is not strictly idempotent:\nonce:  %#v\ntwice: %#v", once, twice)
	}
	if r2.DroppedHallucinations != 0 || r2.CollapsedLoops != 0 {
		t.Fatalf("second pass should perform zero edits, got %+v", r2)
	}
}

func TestApplyContextRulesFlagsHighCPSWarnings(t *testing.T) {
	input := []Segment{
		{StartSec: 0.0, EndSec: 1.0, Text: "这是一句在短短一秒内塞进了超过十四个汉字的极高速测试字幕文本"},
		{StartSec: 2.0, EndSec: 4.0, Text: "正常语速"},
	}

	got, report := ApplyContextRules(input, DefaultContextOptions("zh"))
	if len(got) != 2 {
		t.Fatalf("expected 2 cues kept, got %d", len(got))
	}
	if report.HighCPSCues != 1 || len(report.Warnings) != 1 {
		t.Fatalf("expected 1 high CPS cue warning, got %+v", report)
	}
}

func TestApplyStartMicroLeadClampsToZeroAndPrevEnd(t *testing.T) {
	input := []Segment{
		{StartSec: 0.03, EndSec: 1.00, Text: "First"},
		{StartSec: 1.02, EndSec: 2.00, Text: "Tight gap"},
		{StartSec: 2.50, EndSec: 3.50, Text: "Normal gap"},
	}

	shifted, moved := ApplyStartMicroLead(input, 0.08)
	if moved != 3 {
		t.Fatalf("moved = %d, want 3", moved)
	}
	if shifted[0].StartSec != 0.0 {
		t.Fatalf("first cue should clamp to 0.0, got %.3f", shifted[0].StartSec)
	}
	if math.Abs(shifted[1].StartSec-1.00) > 1e-6 {
		t.Fatalf("second cue should clamp to prev EndSec 1.00, got %.3f", shifted[1].StartSec)
	}
	if math.Abs(shifted[2].StartSec-2.42) > 1e-6 {
		t.Fatalf("third cue should lead by 80ms to 2.42, got %.3f", shifted[2].StartSec)
	}
	if input[2].StartSec != 2.50 {
		t.Fatalf("ApplyStartMicroLead must not mutate input slice")
	}
}
