package report

import (
	"testing"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

func TestBuildGroups(t *testing.T) {
	ds := &model.Dataset{Name: "x", Files: []*model.File{
		{Path: "a.go", Type: model.Code, Subtype: "Go", Unit: model.Tokens, Units: 900, Size: 10},
		{Path: "b.go", Type: model.Code, Subtype: "Go", Unit: model.Tokens, Units: 100, Size: 10, Sampled: true, SampleUnits: 100},
		{Path: "c.go", Type: model.Code, Subtype: "Go", Unit: model.Tokens, Units: 50, Size: 5, Excluded: model.ExDuplicate, SHA256: "h"},
		{Path: "d/p.png", Type: model.Image, Subtype: "PNG", Unit: model.Files, Units: 1, Size: 99},
		{Path: ".env", Type: model.Text, Subtype: "Plain text", Unit: model.Tokens, Excluded: model.ExSecret, SecretRules: []string{"secret file name"}},
	}}
	m := Build(ds, false, false, PII{"b.go": {"email": 2}}, nil)
	if m.Totals.Files != 5 || m.Totals.EligibleFiles != 3 || m.Totals.SampledFiles != 1 {
		t.Fatalf("totals %+v", m.Totals)
	}
	g := m.Groups[0]
	if g.Type != model.Code || g.EligibleUnits != 1000 || g.TargetUnits != 100 || g.Percent != 10 {
		t.Errorf("code group %+v", g)
	}
	if m.Duplicates.Files != 1 || len(m.Privacy.SecretFiles) != 1 || m.Privacy.PIITotals["email"] != 2 {
		t.Errorf("dups %+v privacy %+v", m.Duplicates, m.Privacy)
	}
	if model.Target(model.Files, 3) != 1 || model.Target(model.Files, 26) != 3 {
		t.Error("file target rounding")
	}
}

func TestFormat(t *testing.T) {
	if Thousands(1234567) != "1,234,567" || Duration(3723) != "1:02:03" || Bytes(1536) != "1.5 KB" {
		t.Error("format helpers")
	}
}
