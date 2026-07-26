package billingrand

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"

	"github.com/claude-20max-auto/claude-sepa/internal/claude"
	"github.com/claude-20max-auto/claude-sepa/internal/randomiban"
)

type Profile struct {
	Name       string `json:"name"`
	Country    string `json:"country"`
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postalCode"`
	IBAN       string `json:"iban"`
	DisplayName string `json:"displayName"` // onboarding 用
}

type cityAddr struct {
	City   string
	Postal string
	State  string
	Streets []string
}

var firstNames = []string{
	"Jonas", "Lukas", "Felix", "Noah", "Leon", "Paul", "Finn", "Maximilian",
	"Emma", "Mia", "Hannah", "Sofia", "Anna", "Emilia", "Marie", "Lina",
	"Pierre", "Lucas", "Hugo", "Louis", "Chloe", "Camille", "Manon",
	"Lars", "Daan", "Sem", "Finn", "Emma", "Sophie", "Julia",
	"Marco", "Luca", "Alessandro", "Giulia", "Sofia", "Emma",
}

var lastNames = []string{
	"Mueller", "Schmidt", "Schneider", "Fischer", "Weber", "Meyer", "Wagner", "Becker",
	"Hoffmann", "Schaefer", "Koch", "Bauer", "Richter", "Klein", "Wolf", "Schroeder",
	"Dupont", "Martin", "Bernard", "Dubois", "Moreau", "Laurent",
	"De Vries", "Jansen", "De Boer", "Visser", "Smit",
	"Rossi", "Russo", "Ferrari", "Esposito", "Bianchi",
}

var locales = map[string][]cityAddr{
	"DE": {
		{City: "Berlin", Postal: "10115", Streets: []string{"Friedrichstrasse", "Unter den Linden", "Alexanderplatz", "Torstrasse", "Invalidenstrasse"}},
		{City: "Munich", Postal: "80331", Streets: []string{"Marienplatz", "Leopoldstrasse", "Sendlinger Strasse", "Maximilianstrasse"}},
		{City: "Hamburg", Postal: "20095", Streets: []string{"Moenckebergstrasse", "Reeperbahn", "Spitalerstrasse", "Jungfernstieg"}},
		{City: "Cologne", Postal: "50667", Streets: []string{"Hohe Strasse", "Schildergasse", "Ehrenstrasse", "Aachener Strasse"}},
		{City: "Frankfurt", Postal: "60311", Streets: []string{"Zeil", "Kaiserstrasse", "Schweizer Strasse", "Mainzer Landstrasse"}},
	},
	"BE": {
		{City: "Brussels", Postal: "1050", Streets: []string{"Rue du Trone", "Avenue Louise", "Rue de la Loi", "Chaussee de Waterloo"}},
		{City: "Antwerp", Postal: "2000", Streets: []string{"Meir", "Nationalestraat", "Schoenmarkt", "De Keyserlei"}},
		{City: "Ghent", Postal: "9000", Streets: []string{"Veldstraat", "Korenmarkt", "Flanders Expo", "Sint-Pietersnieuwstraat"}},
	},
	"NL": {
		{City: "Amsterdam", Postal: "1012", Streets: []string{"Damrak", "Kalverstraat", "Prinsengracht", "Herengracht"}},
		{City: "Rotterdam", Postal: "3011", Streets: []string{"Coolsingel", "Lijnbaan", "Witte de Withstraat"}},
		{City: "Utrecht", Postal: "3511", Streets: []string{"Oudegracht", "Vredenburg", "Neude"}},
	},
	"AT": {
		{City: "Vienna", Postal: "1010", Streets: []string{"Kaerntner Strasse", "Mariahilfer Strasse", "Ringstrasse", "Graben"}},
		{City: "Graz", Postal: "8010", Streets: []string{"Herrengasse", "Annenstrasse", "Jakominiplatz"}},
	},
	"FR": {
		{City: "Paris", Postal: "75001", Streets: []string{"Rue de Rivoli", "Avenue des Champs-Elysees", "Boulevard Saint-Germain"}},
		{City: "Lyon", Postal: "69001", Streets: []string{"Rue de la Republique", "Cours Lafayette", "Quai Saint-Antoine"}},
	},
	"ES": {
		{City: "Madrid", Postal: "28001", Streets: []string{"Gran Via", "Calle de Alcala", "Paseo de la Castellana"}},
		{City: "Barcelona", Postal: "08001", Streets: []string{"La Rambla", "Passeig de Gracia", "Carrer de Mallorca"}},
	},
	"IT": {
		{City: "Rome", Postal: "00184", Streets: []string{"Via del Corso", "Via Nazionale", "Via Condotti"}},
		{City: "Milan", Postal: "20121", Streets: []string{"Via Montenapoleone", "Corso Buenos Aires", "Via Torino"}},
	},
	"IE": {
		{City: "Dublin", Postal: "D02", Streets: []string{"Grafton Street", "O'Connell Street", "Dame Street"}},
	},
	"LU": {
		{City: "Luxembourg", Postal: "L-1118", Streets: []string{"Avenue de la Liberte", "Rue de la Poste", "Boulevard Royal"}},
	},
	"PT": {
		{City: "Lisbon", Postal: "1100", Streets: []string{"Avenida da Liberdade", "Rua Augusta", "Rua Garrett"}},
	},
	"FI": {
		{City: "Helsinki", Postal: "00100", Streets: []string{"Mannerheimintie", "Aleksanterinkatu", "Esplanadi"}},
	},
	"LT": {
		{City: "Vilnius", Postal: "01131", Streets: []string{"Gedimino pr.", "Pilies g.", "Vokieciu g."}},
	},
}

var defaultCountries = []string{"DE", "BE", "NL", "AT", "FR", "ES", "IT", "IE", "LU", "PT", "FI", "LT"}

// Random 生成随机账单资料 + 对应国家 IBAN（randomiban.com 算法）。
// preferredCountry 为空时固定德国 DE（SEPA Max 默认）。
func Random(preferredCountry string) (Profile, error) {
	country := strings.ToUpper(strings.TrimSpace(preferredCountry))
	if country == "" {
		country = "DE"
	}
	cities, ok := locales[country]
	if !ok {
		country = "DE"
		cities = locales["DE"]
	}
	loc := cities[randInt(len(cities))]
	street := loc.Streets[randInt(len(loc.Streets))]
	num := 1 + randInt(180)
	floor := 1 + randInt(6)

	name := pick(firstNames) + " " + pick(lastNames)
	iban, err := randomiban.Generate(country)
	if err != nil {
		return Profile{}, err
	}

	postal := loc.Postal
	// 给部分邮编加轻微扰动，避免完全固定
	if country == "DE" && len(postal) == 5 {
		postal = fmt.Sprintf("%05d", 10000+randInt(80000))
	}

	return Profile{
		Name:        name,
		Country:     country,
		Line1:       fmt.Sprintf("%s %d", street, num),
		Line2:       fmt.Sprintf("%dth floor", floor),
		City:        loc.City,
		State:       loc.State,
		PostalCode:  postal,
		IBAN:        iban,
		DisplayName: strings.Split(name, " ")[0],
	}, nil
}

func (p Profile) ToBilling(email string) claude.BillingAddress {
	return claude.BillingAddress{
		Name:       p.Name,
		Email:      email,
		Line1:      p.Line1,
		Line2:      p.Line2,
		City:       p.City,
		State:      p.State,
		PostalCode: p.PostalCode,
		Country:    p.Country,
	}
}

func pick(arr []string) string {
	return arr[randInt(len(arr))]
}

func randInt(n int) int {
	if n <= 0 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}
