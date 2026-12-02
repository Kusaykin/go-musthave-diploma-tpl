package model

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

// Money — сумма в копейках.
type Money int64

const (
	kopecksPerRuble = 100

	MaxMoney Money = 9_999_999_999_999_99
)

var (
	ErrMoneyFormat   = errors.New("money: expected a decimal number")
	ErrMoneyNegative = errors.New("money: must not be negative")
	ErrMoneyTooLarge = errors.New("money: value is too large")

	moneyPattern = regexp.MustCompile(`^(-?)(\d+)(?:\.(\d+))?$`)
)

// ParseMoney разбирает десятичную запись суммы и округляет её до копеек.
func ParseMoney(s string) (Money, error) {
	m := moneyPattern.FindStringSubmatch(s)
	if m == nil {
		return 0, ErrMoneyFormat
	}

	whole, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil || whole > int64(MaxMoney)/kopecksPerRuble {
		return 0, ErrMoneyTooLarge
	}

	kopecks := whole*kopecksPerRuble + roundFraction(m[3])
	if kopecks > int64(MaxMoney) {
		return 0, ErrMoneyTooLarge
	}

	if m[1] == "-" && kopecks != 0 {
		return 0, ErrMoneyNegative
	}

	return Money(kopecks), nil
}

func roundFraction(frac string) int64 {
	var digits [3]int64

	for i := 0; i < len(digits) && i < len(frac); i++ {
		digits[i] = int64(frac[i] - '0')
	}

	kopecks := digits[0]*10 + digits[1]
	if digits[2] >= 5 {
		kopecks++
	}

	return kopecks
}

// String возвращает сумму с двумя знаками после точки: «500.50».
func (m Money) String() string {
	sign, whole, frac := m.split()

	return fmt.Sprintf("%s%d.%02d", sign, whole, frac)
}

// MarshalJSON выводит сумму JSON-числом без незначащих нулей: 500.5, 42.
func (m Money) MarshalJSON() ([]byte, error) {
	sign, whole, frac := m.split()

	switch {
	case frac == 0:
		return fmt.Appendf(nil, "%s%d", sign, whole), nil
	case frac%10 == 0:
		return fmt.Appendf(nil, "%s%d.%d", sign, whole, frac/10), nil
	default:
		return fmt.Appendf(nil, "%s%d.%02d", sign, whole, frac), nil
	}
}

func (m *Money) UnmarshalJSON(data []byte) error {
	v, err := ParseMoney(string(data))
	if err != nil {
		return err
	}

	*m = v

	return nil
}

func (m Money) split() (sign string, whole, frac uint64) {
	abs := uint64(m)
	if m < 0 {
		sign = "-"
		abs = -abs
	}

	return sign, abs / kopecksPerRuble, abs % kopecksPerRuble
}
