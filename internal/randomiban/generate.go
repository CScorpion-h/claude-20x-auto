package randomiban

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
)

// 对齐 http://randomiban.com/static/mapp4.js 的 SEPA 常用国家生成逻辑。

var isoByName = map[string]string{
	"Germany": "DE", "Netherlands": "NL", "Belgium": "BE", "France": "FR",
	"Austria": "AT", "Spain": "ES", "Italy": "IT", "Ireland": "IE",
	"Lithuania": "LT", "Luxembourg": "LU", "Portugal": "PT", "Finland": "FI",
	"UK": "GB", "Sweden": "SE", "Denmark": "DK", "Poland": "PL",
}

var nameByISO = map[string]string{
	"DE": "Germany", "NL": "Netherlands", "BE": "Belgium", "FR": "France",
	"AT": "Austria", "ES": "Spain", "IT": "Italy", "IE": "Ireland",
	"LT": "Lithuania", "LU": "Luxembourg", "PT": "Portugal", "FI": "Finland",
	"GB": "UK", "SE": "Sweden", "DK": "Denmark", "PL": "Poland",
}

var countryLength = map[string]int{
	"Germany": 22, "Netherlands": 18, "Belgium": 16, "France": 27,
	"Austria": 20, "Spain": 24, "Italy": 27, "Ireland": 22,
	"Lithuania": 20, "Luxembourg": 20, "Portugal": 25, "Finland": 18,
	"UK": 22, "Sweden": 24, "Denmark": 18, "Poland": 28,
}

var characterCountries = map[string]int{
	"Germany": 0, "Netherlands": 4, "Belgium": 0, "France": 0,
	"Austria": 0, "Spain": 0, "Italy": 1, "Ireland": 4,
	"Lithuania": 0, "Luxembourg": 0, "Portugal": 0, "Finland": 0,
	"UK": 4, "Sweden": 0, "Denmark": 0, "Poland": 0,
}

var (
	nlBanks         = []string{"ABNA", "RABO", "INGB"}
	belgiumSort     = []string{"199", "173", "798", "587", "988", "817", "978", "548", "897", "557", "631", "519", "953", "663", "456", "233", "954", "812", "999", "561", "549", "957", "485", "321", "436", "429", "131", "735", "878"}
	austriaSort     = []string{"14000", "19360", "19470", "11000", "54000", "12000", "20604", "32000", "60000", "20404", "36218", "32195", "66163", "34000", "20111", "22500"}
	spanishSort     = []string{"2100", "2095", "0081", "2080", "0182", "0487", "0075", "3190", "2038", "1465", "3004", "0128"}
	barclaysSort    = []string{"200318", "200326", "200353", "200378", "200380", "200384", "200395", "200401", "200404"}
	monacoSort      = []string{"12739", "10096", "14508", "17569", "30003"}
	monacoSort1     = []string{"00070", "00050", "00040", "00030"}
	portugalSort    = []string{"00350651"}
)

// Generate 按 randomiban.com 国家名或 ISO 码生成 IBAN。
func Generate(country string) (string, error) {
	name := normalizeCountry(country)
	if name == "" {
		return "", fmt.Errorf("不支持的国家: %s", country)
	}
	iso := isoByName[name]
	length := countryLength[name]

	var bban string
	switch name {
	case "Germany":
		// mapp4.js: "50010517" + num_gen3(IBAN_length - 12)
		bban = "50010517" + numGen(length-12)
	case "Netherlands":
		bban = pick(nlBanks) + numGen(10)
	case "Belgium":
		part := pick(belgiumSort) + numGen(length-9)
		bban = part + fmt.Sprintf("%02d", modInt(part, 97))
	case "Austria":
		bban = pick(austriaSort) + numGen(length-9)
	case "Luxembourg":
		bban = "010" + numGen(length-7)
	case "Ireland":
		// 站点原式 IBAN_length-16 会得到 20 位；这里按总长 22 校正为 BBAN=18
		bban = "BOFI900017" + numGen(length-4-10)
	case "Poland":
		bban = "10902402" + numGen(length-12)
	case "Denmark":
		bban = "5051" + numGen(length-8)
	case "UK":
		bban = "BARC" + pick(barclaysSort) + numGen(length-4-4-6)
	case "Spain":
		bban = spanishBBAN()
	case "Portugal":
		part := pick(portugalSort) + numGen(length-14)
		bban = part + portugalCheck(part)
	case "Italy":
		bban = italyBBAN(length)
	case "France":
		bban = franceBBAN()
	default:
		// mapp4.js default
		mid := characterCountries[name]
		numericSuffix := length - 4 - mid
		bban = charGen(mid) + numGen(numericSuffix)
	}

	iban := calcChecksum(iso, bban)
	if len(iban) != length {
		return "", fmt.Errorf("生成长度异常: got=%d want=%d iban=%s", len(iban), length, iban)
	}
	return iban, nil
}

// GenerateForISO 便捷方法。
func GenerateForISO(iso string) (string, error) {
	return Generate(iso)
}

func SupportedISOs() []string {
	return []string{"DE", "NL", "BE", "FR", "AT", "ES", "IT", "IE", "LT", "LU", "PT", "FI", "GB", "SE", "DK", "PL"}
}

func normalizeCountry(in string) string {
	in = strings.TrimSpace(in)
	if in == "" {
		return "Germany"
	}
	if n, ok := nameByISO[strings.ToUpper(in)]; ok {
		return n
	}
	// Germany / netherlands
	for name := range isoByName {
		if strings.EqualFold(name, in) || strings.EqualFold(strings.ReplaceAll(name, "_", " "), in) {
			return name
		}
	}
	return ""
}

func calcChecksum(countryCode, randomPart string) string {
	checkString := replaceChars(randomPart + countryCode + "00")
	checksum := bankAccountKey(checkString)
	return countryCode + checksum + randomPart
}

func replaceChars(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteString(fmt.Sprintf("%d", int(r-'A'+10)))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// 对齐 mapp4.js String.prototype.bankAccountKey
func bankAccountKey(str string) string {
	var deb string
	for {
		if len(str) == 0 {
			break
		}
		end := 12
		if end > len(str) {
			end = len(str)
		}
		deb = str[:end]
		rest := str[end:]
		if rest == "" {
			break
		}
		str = fmt.Sprintf("%d%s", modInt(deb, 97), rest)
	}
	rst := 98 - modInt(deb, 97)
	return fmt.Sprintf("%02d", rst)
}

func numGen(n int) string {
	if n <= 0 {
		return ""
	}
	const pool = "123456789"
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = pool[randInt(len(pool))]
	}
	return string(out)
}

func charGen(n int) string {
	if n <= 0 {
		return ""
	}
	const pool = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = pool[randInt(len(pool))]
	}
	return string(out)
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

func mustInt(s string) int {
	bi := new(big.Int)
	if _, ok := bi.SetString(s, 10); ok {
		if bi.IsInt64() {
			return int(bi.Int64())
		}
		// 超大数场景仅用于取模调用方，这里退回低 63 位无意义；改用 0
		return 0
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			continue
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func modInt(s string, m int) int {
	bi := new(big.Int)
	if _, ok := bi.SetString(s, 10); !ok {
		return 0
	}
	return int(new(big.Int).Mod(bi, big.NewInt(int64(m))).Int64())
}

func spanishBBAN() string {
	bnb := pick(spanishSort) + numGen(4)
	bnb2 := "00" + bnb
	account := numGen(10)
	first := mod11(bnb2)
	second := mod11(account)
	return bnb2[2:10] + fmt.Sprintf("%d%d", first, second) + account
}

func mod11(input string) int {
	cifras := []int{1, 2, 4, 8, 5, 10, 9, 7, 3, 6}
	cheqeo := 0
	for i := 0; i < 10 && i < len(input); i++ {
		cheqeo += int(input[i]-'0') * cifras[i]
	}
	cheqeo = 11 - (cheqeo % 11)
	if cheqeo == 11 {
		cheqeo = 0
	}
	if cheqeo == 10 {
		cheqeo = 1
	}
	return cheqeo
}

func portugalCheck(input string) string {
	port := []int{73, 17, 89, 38, 62, 45, 53, 15, 50, 5, 49, 34, 81, 76, 27, 90, 9, 30, 3}
	sum := 0
	for i := 0; i < 19 && i < len(input); i++ {
		sum += int(input[i]-'0') * port[i]
	}
	x := 97 - (sum % 97)
	return fmt.Sprintf("%02d", x)
}

func italyBBAN(length int) string {
	numeric := "0300203280" + numGen(length-15)
	italyMap := map[byte]int{'0': 1, '1': 0, '2': 5, '3': 7, '4': 9, '5': 13, '6': 15, '7': 17, '8': 19, '9': 21}
	italyCIN := "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	yy, xx := 0, 0
	for i := 1; i < 22 && i < len(numeric); i += 2 {
		yy += int(numeric[i] - '0')
	}
	for j := 0; j < 22 && j < len(numeric); j += 2 {
		xx += italyMap[numeric[j]]
	}
	ll := (xx + yy) % 26
	return string(italyCIN[ll]) + numeric
}

func franceBBAN() string {
	bank := mustInt(pick(monacoSort))
	y := pick(monacoSort1)
	z := numGen(10) + charGen(1)
	x := ribCheck(bank, mustInt(y), z)
	return fmt.Sprintf("%d%s%s%02d", bank, y, z, x)
}

func ribCheck(input, inp int, iny string) int {
	rib := replaceChars2(iny)
	t := 97 - ((89*input + 15*inp + 3*mustInt(rib)) % 97)
	return t
}

func replaceChars2(input string) string {
	conv := map[rune]rune{
		'A': '1', 'B': '2', 'C': '3', 'D': '4', 'E': '5', 'F': '6', 'G': '7', 'H': '8', 'I': '9',
		'J': '1', 'K': '2', 'L': '3', 'M': '4', 'N': '5', 'O': '6', 'P': '7', 'Q': '8', 'R': '9',
		'S': '2', 'T': '3', 'U': '4', 'V': '5', 'W': '6', 'X': '7', 'Y': '8', 'Z': '9',
	}
	var b strings.Builder
	for _, r := range input {
		if v, ok := conv[r]; ok {
			b.WriteRune(v)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
