package utils

import (
	"math/rand"
	"strings"
	"time"
)

const base62Chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

var random = rand.New(rand.NewSource(time.Now().UnixNano()))

func GetBase36(length int) string {
	sb := strings.Builder{}

	for i := 0; i < length; i++ {
		sb.WriteByte(base62Chars[random.Intn(36)])
	}

	return sb.String()
}

func GenerateIdForEntity(entityName string, length int) string {
	sb := strings.Builder{}

	sb.WriteString(entityName)
	sb.WriteString("_")
	sb.WriteString(GetBase36(length))

	return sb.String()
}

func RandomInt(min, max int) int {
	return random.Intn(max-min+1) + min
}
