package luhn

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValid(t *testing.T) {
	tests := []struct {
		name   string
		number string
		want   bool
	}{
		{"пример загрузки из ТЗ", "12345678903", true},
		{"пример списка из ТЗ", "9278923470", true},
		{"пример списания из ТЗ", "2377225624", true},
		{"нечётная длина", "346436439", true},
		{"номер карты", "4561261212345467", true},
		{"один ноль", "0", true},
		{"одни нули", "0000", true},
		{"длиннее int64", strings.Repeat("0", 60) + "12345678903", true},
		{"неверная контрольная цифра", "12345678904", false},
		{"перестановка соседних цифр", "12345687903", false},
		{"одна цифра", "1", false},
		{"пустая строка", "", false},
		{"буквы", "1234567890a", false},
		{"пробел внутри", "1234 5678903", false},
		{"пробел в конце", "12345678903 ", false},
		{"перевод строки", "12345678903\n", false},
		{"знак минус", "-12345678903", false},
		{"точка", "123456789.03", false},
		{"не ASCII-цифры", "１２３４５６７８９０３", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Valid(tt.number))
		})
	}
}
