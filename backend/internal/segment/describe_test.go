package segment_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// Covers: FR-AUD-09
func TestDescribeRule_SampleBriefGolden(t *testing.T) {
	r, err := segment.Decode([]byte(sampleBriefRule))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	got := segment.Describe(r)
	want := segment.Description{
		Sentence: "İstanbul'daki, son 30 günde en az 1 kez sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar.",
		Conditions: []string{
			"Şehir: İstanbul",
			"Sepete ekleme: son 30 günde en az 1 kez",
			"Satın alma: son 30 günde hiç yok",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Describe(sample brief) =\n  %q\n  %q\nwant\n  %q\n  %q", got.Sentence, got.Conditions, want.Sentence, want.Conditions)
	}
}

// Covers: FR-AUD-09
func TestDescribeRule_CoversEveryWhitelistedFieldOperatorPair(t *testing.T) {
	cases := []struct {
		cond     segment.Condition
		sentence string
		line     string
	}{
		{segment.Condition{Field: segment.FieldCity, Op: segment.OpEq, Value: strp("İzmir")},
			"İzmir'deki kullanıcılar.", "Şehir: İzmir"},
		{cityIn("Ankara", "İzmir", "Gaziantep"),
			"Ankara, İzmir veya Gaziantep'teki kullanıcılar.", "Şehir: Ankara, İzmir, Gaziantep"},
		{segment.Condition{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(30)},
			"30 yaş ve üstü kullanıcılar.", "Yaş: 30 yaş ve üstü"},
		{segment.Condition{Field: segment.FieldAge, Op: segment.OpLte, Max: intp(45)},
			"45 yaş ve altı kullanıcılar.", "Yaş: 45 yaş ve altı"},
		{segment.Condition{Field: segment.FieldAge, Op: segment.OpBetween, Min: intp(25), Max: intp(40)},
			"25 ile 40 yaş arası kullanıcılar.", "Yaş: 25 ile 40 yaş arası"},
		{segment.Condition{Field: segment.FieldCartAdd, Op: segment.OpAtLeast, Count: intp(2), WithinDays: intp(7)},
			"Son 7 günde en az 2 kez sepetine ürün ekleyen kullanıcılar.", "Sepete ekleme: son 7 günde en az 2 kez"},
		{segment.Condition{Field: segment.FieldCartAdd, Op: segment.OpNone, WithinDays: intp(7)},
			"Son 7 günde sepetine ürün eklemeyen kullanıcılar.", "Sepete ekleme: son 7 günde hiç yok"},
		{segment.Condition{Field: segment.FieldPurchase, Op: segment.OpAtLeast, Count: intp(1), WithinDays: intp(90)},
			"Son 90 günde en az 1 kez alışveriş yapan kullanıcılar.", "Satın alma: son 90 günde en az 1 kez"},
		{segment.Condition{Field: segment.FieldPurchase, Op: segment.OpNone, WithinDays: intp(90)},
			"Son 90 günde alışveriş yapmayan kullanıcılar.", "Satın alma: son 90 günde hiç yok"},
		{segment.Condition{Field: segment.FieldProductView, Op: segment.OpAtLeast, Count: intp(5), WithinDays: intp(14)},
			"Son 14 günde en az 5 kez ürün görüntüleyen kullanıcılar.", "Ürün görüntüleme: son 14 günde en az 5 kez"},
		{segment.Condition{Field: segment.FieldProductView, Op: segment.OpNone, WithinDays: intp(14)},
			"Son 14 günde ürün görüntülemeyen kullanıcılar.", "Ürün görüntüleme: son 14 günde hiç yok"},
	}

	// Every pair the whitelist accepts must be among the cases above.
	covered := map[string]bool{}
	for _, c := range cases {
		if errs := segment.Validate(rule(c.cond), catalog); errs != nil {
			t.Fatalf("case %s %s is not a valid rule: %v", c.cond.Field, c.cond.Op, errs)
		}
		covered[string(c.cond.Field)+" "+string(c.cond.Op)] = true
		d := segment.Describe(rule(c.cond))
		if d.Sentence != c.sentence || len(d.Conditions) != 1 || d.Conditions[0] != c.line {
			t.Errorf("Describe(%s %s) = %q %q, want %q %q", c.cond.Field, c.cond.Op, d.Sentence, d.Conditions, c.sentence, c.line)
		}
	}
	for _, info := range segment.FieldCatalog() {
		for _, op := range info.Ops {
			if !covered[string(info.Field)+" "+string(op)] {
				t.Errorf("no description case for %s %s", info.Field, op)
			}
		}
	}

	// The description comes from the rule only: an unsupported criterion the LLM wrote
	// never appears in it.
	r := rule(cityIn("Ankara"))
	r.UnsupportedCriteria = []string{"<script>alert(1)</script> zengin olanlar"}
	if d := segment.Describe(r); strings.Contains(d.Sentence, "zengin") || strings.Contains(strings.Join(d.Conditions, " "), "script") {
		t.Errorf("Describe used LLM text: %+v", d)
	}
}
