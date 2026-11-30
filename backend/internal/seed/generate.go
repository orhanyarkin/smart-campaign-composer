// Package seed builds the deterministic demo data (A-09, FR-SEED-01) and loads it: 5,000
// users in about 15 cities, with Turkish names, channel consents and behaviour events,
// plus the edge-case users the tests and the §4.5 SMS budget rely on.
//
// Event times are generated relative to "now". The first load stores that "now" as the
// anchor; every later start shifts the events by (now - anchor) and moves the anchor, so
// a database volume created weeks ago still gives the same sample audience.
package seed

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"time"
)

// DefaultRNGSeed is the seed of the demo data. Changing it changes every random user.
const DefaultRNGSeed uint64 = 20261128

// UserCount is the number of users the seed creates, edge cases included.
const UserCount = 5000

// The event kinds of the whitelist (FR-AUD-02), as stored in user_events.kind.
const (
	CartAdd     = "cart_add"
	Purchase    = "purchase"
	ProductView = "product_view"
)

// User is one row of users. Phone and Email are empty when the user has none; the
// loader stores that as NULL.
type User struct {
	ID           int64
	FirstName    string
	Phone        string
	Email        string
	City         string
	BirthDate    time.Time // a UTC date at midnight
	SMSConsent   bool
	EmailConsent bool
}

// Event is one row of user_events.
type Event struct {
	UserID     int64
	Kind       string
	OccurredAt time.Time
}

// Dataset is everything the seed loads.
type Dataset struct {
	Cities []string
	Users  []User
	Events []Event
}

// city is a canonical name (A-10) and its share of the random users, in percent.
type city struct {
	name   string
	weight int
}

// Istanbul is the city of the sample brief and of the edge-case users.
const Istanbul = "İstanbul"

var cities = []city{
	{Istanbul, 25}, {"Ankara", 11}, {"İzmir", 9}, {"Bursa", 6}, {"Antalya", 6},
	{"Adana", 5}, {"Konya", 5}, {"Samsun", 5}, {"Gaziantep", 4}, {"Şanlıurfa", 4},
	{"Kocaeli", 4}, {"Mersin", 4}, {"Diyarbakır", 4}, {"Kayseri", 4}, {"Eskişehir", 4},
}

// firstNames are the random users' names. None is longer than 29 runes, so the 30-rune
// edge case stays the longest name in the seed (A-09, §4.5).
var firstNames = []string{
	"Ayşe", "Fatma", "Emine", "Hatice", "Zeynep", "Elif", "Meryem", "Şerife", "Zehra",
	"Sultan", "Hanife", "Merve", "Özlem", "Esra", "Büşra", "Gülşen", "Çiğdem", "Dilek",
	"Nur", "Ebru", "Tuğba", "Gizem", "Sevgi", "Yıldız", "Ayşegül", "Gülçin", "Şule",
	"Defne", "Ecrin", "Ela", "Ayşe Nur", "Fatma Zehra",
	"Mehmet", "Mustafa", "Ahmet", "Ali", "Hüseyin", "Hasan", "İbrahim", "İsmail",
	"Osman", "Yusuf", "Murat", "Ömer", "Ramazan", "Halil", "Süleyman", "Abdullah",
	"Mahmut", "Recep", "Emre", "Burak", "Oğuz", "Çağrı", "Doğan", "Gökhan", "Barış",
	"Yiğit", "Kerem", "Eymen", "Göktuğ", "Muhammed Emin",
}

// The edge-case users (A-09). They have fixed ids below firstRandomID.
const (
	// Users A-D of §4.4, in İstanbul with both consents and both contacts.
	UserA int64 = 1
	UserB int64 = 2
	UserC int64 = 3
	UserD int64 = 4

	UserEmptyName      int64 = 5
	UserWhitespaceName int64 = 6
	UserLongestName    int64 = 7
	UserLowercaseName  int64 = 8
	UserUppercaseName  int64 = 9
	UserNoPhone        int64 = 10 // SMS consent, but no phone
	UserNoEmail        int64 = 11 // email consent, but no email
	UserNoContact      int64 = 12 // both consents, neither contact

	firstRandomID int64 = 13
)

// LongestName is the one 30-rune first name in the seed (§4.5).
const LongestName = "Şükriye Gülçiçek Ayşegül Özlem"

const day = 24 * time.Hour

// Generate returns the dataset for rngSeed with every time relative to now. The same
// rngSeed and now give the same dataset.
func Generate(rngSeed uint64, now time.Time) Dataset {
	now = now.UTC().Truncate(time.Microsecond)
	// A fixed algorithm with a fixed seed: math/rand/v2 documents PCG's output as stable.
	rng := rand.New(rand.NewPCG(rngSeed, rngSeed^0x9e3779b97f4a7c15)) //nolint:gosec // G404: demo data must be reproducible, not secret
	g := generator{rng: rng, now: now}

	d := Dataset{}
	for _, c := range cities {
		d.Cities = append(d.Cities, c.name)
	}
	g.edgeCases(&d)
	for id := firstRandomID; id <= UserCount; id++ {
		g.randomUser(&d, id)
	}
	return d
}

type generator struct {
	rng *rand.Rand
	now time.Time
}

// ago is the time days before now, at microsecond precision, as Postgres stores it.
func (g generator) ago(days float64) time.Time {
	return g.now.Add(-time.Duration(days * float64(day))).Truncate(time.Microsecond)
}

// between returns a random number of days in [lo, hi).
func (g generator) between(lo, hi float64) float64 { return lo + g.rng.Float64()*(hi-lo) }

func (g generator) birthDate() time.Time {
	age := 18 + g.rng.IntN(58) // 18-75
	y, m, dd := g.now.AddDate(-age, 0, -g.rng.IntN(365)).Date()
	return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC)
}

func phone(id int64) string { return fmt.Sprintf("+90555%07d", id) }
func email(id int64) string { return fmt.Sprintf("user%05d@example.com", id) }

func (g generator) edgeCases(d *Dataset) {
	add := func(id int64, name string, events ...Event) {
		d.Users = append(d.Users, User{
			ID: id, FirstName: name, Phone: phone(id), Email: email(id), City: Istanbul,
			BirthDate: g.birthDate(), SMSConsent: true, EmailConsent: true,
		})
		for _, e := range events {
			e.UserID = id
			d.Events = append(d.Events, e)
		}
	}
	at := func(kind string, days float64) Event { return Event{Kind: kind, OccurredAt: g.ago(days)} }

	// §4.4: the sample brief's rule is city in [İstanbul], cart_add at_least 1 within 30
	// days, purchase none within 30 days. Times are days before now.
	add(UserA, "Aylin", at(CartAdd, 25), at(Purchase, 20), at(CartAdd, 5))
	add(UserB, "Burak", at(CartAdd, 10), at(Purchase, 40))
	add(UserC, "Cem", at(CartAdd, 40))
	add(UserD, "Deniz", at(CartAdd, 3), at(Purchase, 1))

	// The name edge cases are in the sample audience (a cart add a week ago, no purchase),
	// so the renderer and the SMS budget meet them on the sample brief.
	cart := at(CartAdd, 7)
	add(UserEmptyName, "", cart)
	add(UserWhitespaceName, "   ", cart)
	add(UserLongestName, LongestName, cart)
	add(UserLowercaseName, "ılgın", cart)
	add(UserUppercaseName, "İSMAİL", cart)
	add(UserNoPhone, "Selin", cart)
	add(UserNoEmail, "Kaan", cart)
	add(UserNoContact, "Ece", cart)
	for i := range d.Users {
		switch d.Users[i].ID {
		case UserNoPhone:
			d.Users[i].Phone = ""
		case UserNoEmail:
			d.Users[i].Email = ""
		case UserNoContact:
			d.Users[i].Phone, d.Users[i].Email = "", ""
		}
	}
}

// randomUser adds one random user and their events. The event times keep clear of the
// 30-day mark (no event between 29.5 and 30.5 days ago), so the sample audience does not
// depend on the minute the seed ran.
func (g generator) randomUser(d *Dataset, id int64) {
	u := User{
		ID:           id,
		FirstName:    firstNames[g.rng.IntN(len(firstNames))],
		City:         g.city(),
		BirthDate:    g.birthDate(),
		SMSConsent:   g.rng.IntN(100) < 70,
		EmailConsent: g.rng.IntN(100) < 80,
	}
	if g.rng.IntN(100) >= 3 {
		u.Phone = phone(id)
	}
	if g.rng.IntN(100) >= 3 {
		u.Email = email(id)
	}
	d.Users = append(d.Users, u)

	add := func(kind string, n int, lo, hi float64) {
		for range n {
			d.Events = append(d.Events, Event{UserID: id, Kind: kind, OccurredAt: g.ago(g.between(lo, hi))})
		}
	}
	const (
		recentLo, recentHi = 0.5, 29.5
		olderLo, olderHi   = 30.5, 365
	)
	switch p := g.rng.IntN(100); {
	case p < 30: // added to the cart lately and bought nothing since: the sample audience
		add(CartAdd, 1+g.rng.IntN(2), recentLo, recentHi)
		add(Purchase, g.rng.IntN(3), olderLo, olderHi)
	case p < 45: // added to the cart and bought lately
		add(CartAdd, 1+g.rng.IntN(2), recentLo, recentHi)
		add(Purchase, 1+g.rng.IntN(2), recentLo, recentHi)
	case p < 70: // active only more than 30 days ago
		add(CartAdd, g.rng.IntN(3), olderLo, olderHi)
		add(Purchase, g.rng.IntN(3), olderLo, olderHi)
	default: // only browses
	}
	add(ProductView, g.rng.IntN(9), recentLo, olderHi)
}

// Cities returns the names of the seed's cities, sorted as the catalog query sorts them
// (segment.LoadCatalog), so code without a database, such as the eval, builds the same
// catalog the app loads.
func Cities() []string {
	names := make([]string, 0, len(cities))
	for _, c := range cities {
		names = append(names, c.name)
	}
	slices.Sort(names)
	return names
}

func (g generator) city() string {
	n := g.rng.IntN(100)
	for _, c := range cities {
		if n < c.weight {
			return c.name
		}
		n -= c.weight
	}
	return cities[len(cities)-1].name
}
