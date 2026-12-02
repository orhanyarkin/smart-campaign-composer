package segment

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
)

// FieldInfo describes one whitelisted field for the catalog. The UI shows it when a
// brief asks for something the whitelist cannot express (FR-AUD-05, GET
// /api/segment/catalog), so the description is written for the marketer: what can be
// asked, with an example, in plain Turkish (ui-taste "Writing for the marketer").
type FieldInfo struct {
	Field       Field  `json:"field"`
	Label       string `json:"label"`
	Ops         []Op   `json:"ops"`
	Description string `json:"description"`
}

// FieldCatalog is the whitelist in catalog order, with a Turkish label and description.
func FieldCatalog() []FieldInfo {
	// Each description leads with an example in the words of a brief, then says the
	// bounds in a short sentence (the ux-reviewer's finding after slice 2).
	itoa := strconv.Itoa
	event := func(example string) string {
		return "Örnek: " + example + ". Süre " + itoa(MinWithinDays) + " ile " + itoa(MaxWithinDays) +
			" gün arası olabilir. Sayı " + itoa(MinCount) + " ile " + itoa(MaxCount) + " arası ya da “hiç” olabilir."
	}
	return []FieldInfo{
		{FieldCity, "Şehir", opNames(whitelist[FieldCity]),
			"Örnek: İstanbul ya da Ankara'daki kullanıcılar. En fazla " + itoa(MaxCities) + " şehir seçilebilir."},
		{FieldAge, "Yaş", opNames(whitelist[FieldAge]),
			"Örnek: 25 ile 40 yaş arası, ya da 30 yaş ve üstü. Yaş " + itoa(MinAge) + " ile " + itoa(MaxAge) + " arası olabilir."},
		{FieldCartAdd, "Sepete ekleme", opNames(eventOps),
			event("son 30 günde en az 1 kez sepete ürün ekleyenler")},
		{FieldPurchase, "Satın alma", opNames(eventOps),
			event("son 30 günde hiç alışveriş yapmayanlar")},
		{FieldProductView, "Ürün görüntüleme", opNames(eventOps),
			event("son 7 günde en az 3 kez ürün görüntüleyenler")},
	}
}

// LoadCatalog reads the canonical city names (A-10).
func LoadCatalog(ctx context.Context, pool *pgxpool.Pool) (Catalog, error) {
	rows, err := pool.Query(ctx, "SELECT name FROM cities ORDER BY name")
	if err != nil {
		return Catalog{}, fmt.Errorf("reading the cities: %w", err)
	}
	defer rows.Close()
	cat := Catalog{Cities: []string{}}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return Catalog{}, fmt.Errorf("reading the cities: %w", err)
		}
		cat.Cities = append(cat.Cities, name)
	}
	if err := rows.Err(); err != nil {
		return Catalog{}, fmt.Errorf("reading the cities: %w", err)
	}
	return cat, nil
}
