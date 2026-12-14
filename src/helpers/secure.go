package helpers

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"math/rand"
	"strings"

	"go.mongodb.org/mongo-driver/bson/primitive"
	middlewares "orlangur.link/services/mini.note/handlers"
)

// GetUserID -> return convert object id
func GetUserID(ctx context.Context) (primitive.ObjectID, error) {
	claims, ok := middlewares.GetJWTClaims(ctx)
	if !ok || claims["user"] == nil {
		return primitive.ObjectID{}, errors.New("in JWT token not section 'user'")
	}

	userObject, ok := claims["user"].(map[string]interface{})
	if !ok {
		return primitive.ObjectID{}, errors.New("invalid user object format")
	}
	userID, err := primitive.ObjectIDFromHex(userObject["id"].(string))
	return userID, err
}

// RandomString -> generate random string
func RandomString(n int) string {
	var alphabet = []rune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789!@#$%^&*()_-+")
	var sb strings.Builder
	sb.Grow(n)
	alphabetSize := len(alphabet)
	for i := 0; i < n; i++ {
		ch := alphabet[rand.Intn(alphabetSize)]
		sb.WriteRune(ch)
	}
	return sb.String()
}

// RandomHash -> generate random hash from
func RandomHash(s string) string {
	hash := s
	if hash == "" {
		hash = RandomString(32)
	}
	data := []byte(hash)
	return fmt.Sprintf("%x", md5.Sum(data))
}
