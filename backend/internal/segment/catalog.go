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
	itoa := strconv.Itoa
	event := func(did, didNot, example string) string {
		return "Son " + itoa(MinWithinDays) + " ile " + itoa(MaxWithinDays) + " gün içinde en az kaç kez " + did +
			" (" + itoa(MinCount) + " ile " + itoa(MaxCount) + " arası) ya da hiç " + didNot + ". Örnek: " + example + "."
	}
	return []FieldInfo{
		{FieldCity, "Şehir", opNames(whitelist[FieldCity]),
			"Bir şehir ya da en fazla " + itoa(MaxCities) + " şehir. Örnek: İstanbul ya da Ankara'daki kullanıcılar."},
		{FieldAge, "Yaş", opNames(whitelist[FieldAge]),
			itoa(MinAge) + " ile " + itoa(MaxAge) + " arası bir alt sınır, üst sınır ya da aralık. Örnek: 25 ile 40 yaş arası."},
		{FieldCartAdd, "Sepete ekleme", opNames(eventOps),
			event("sepete ürün eklediği", "eklemediği", "son 30 günde en az 1 kez sepete ürün ekleyenler")},
		{FieldPurchase, "Satın alma", opNames(eventOps),
			event("alışveriş yaptığı", "yapmadığı", "son 30 günde alışveriş yapmayanlar")},
		{FieldProductView, "Ürün görüntüleme", opNames(eventOps),
			event("ürün görüntülediği", "görüntülemediği", "son 7 günde en az 3 kez ürün görüntüleyenler")},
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
