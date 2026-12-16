package middlewares

import (
	"context"
	"crypto/md5"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"orlangur.link/services/mini.note/models"
)

type ctxKey string

type Middleware struct {
	RC *redis.Client
}

const claimsKey ctxKey = "jwtClaims"

func GetJWTClaims(ctx context.Context) (jwt.MapClaims, bool) {
	claims, ok := ctx.Value(claimsKey).(jwt.MapClaims)
	return claims, ok
}

// IsAuthorized -> verify jwt header
func (m *Middleware) IsAuthorized(next http.Handler) http.Handler {
	var errors models.Error
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, check, err := IsCheckJWTHS256(w, r)
		if !check {
			errors.Code = 0
			errors.Message = err
			AuthorizationResponse(errors, w)
			return
		}

		if jti, exists := claims["jti"].(string); exists && jti != "" {
			isBlackListed, _ := m.RC.Exists(r.Context(), "blacklist:"+jti).Result()
			if isBlackListed > 0 {
				errors.Code = 2
				errors.Message = "Token has been revoked"
				AuthorizationResponse(errors, w)
				return
			}
		}
		ctx := context.WithValue(r.Context(), claimsKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// IsCheckJWTHS256 -> check JWT token algorithm HS256
func IsCheckJWTHS256(response http.ResponseWriter, request *http.Request) (jwt.MapClaims, bool, string) {
	if request.Header["Authorization"] != nil {
		aToken := strings.Split(request.Header["Authorization"][0], " ")
		if len(aToken) > 1 {
			mySigningKey := []byte(DotEnvVariable("JWT_SECRET", ""))
			token, err := jwt.Parse(aToken[1], func(token *jwt.Token) (interface{}, error) {
				if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
					return false, fmt.Errorf("unexpected siging method: %v", token.Header["alg"])
				}
				return mySigningKey, nil
			})

			if err != nil {
				return nil, false, err.Error()
			}

			if claims, ok := token.Claims.(jwt.MapClaims); ok && token.Valid {
				return claims, true, ""
			}
			return nil, false, "Invalid JWT token"
		}
		return nil, false, "Invalid JWT token"
	}
	return nil, false, "Not authorized"
}

// IsCheckJWTRS256 -> check JWT token algorithm RS256
func IsCheckJWTRS256(response http.ResponseWriter, request *http.Request) (jwt.MapClaims, bool, string) {
	SecretKey := "-----BEGIN CERTIFICATE-----\n" + DotEnvVariable("JWT_SECRET", "") + "\n-----END CERTIFICATE-----"

	if request.Header["Authorization"] != nil {

		key, err := jwt.ParseRSAPublicKeyFromPEM([]byte(SecretKey))
		if err != nil {
			fmt.Println(err)
			return nil, false, "Not Authorized"
		}

		aToken := strings.Split(request.Header["Authorization"][0], " ")
		if len(aToken) > 1 {
			token, err := jwt.Parse(aToken[1], func(token *jwt.Token) (interface{}, error) {
				if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
					return nil, fmt.Errorf("there was an error")
				}
				return key, nil
			})

			if err != nil {
				return nil, false, err.Error()
			}

			if claims, ok := token.Claims.(jwt.MapClaims); ok && token.Valid {
				return claims, true, ""
			}
		} else {
			//AuthorizationResponse("Invalid JWT token", response)
			return nil, false, "Invalid JWT token"
		}
	} else {
		//AuthorizationResponse("Not Authorized", response)
		return nil, false, "Not Authorized"
	}
	return nil, false, ""
}

// GenerateJWT -> generate jwt
func GenerateJWT(ctx context.Context, rc *redis.Client, user models.User) (models.JWT, error) {
	var JWT models.JWT

	mySigningKey := []byte(DotEnvVariable("JWT_SECRET", ""))
	minute, _ := strconv.Atoi(DotEnvVariable("JWT_LIFETIME", "15"))
	day, _ := strconv.Atoi(DotEnvVariable("JWT_LIFETIME_REFRESH", "7"))
	expirationTime := time.Now().Add(time.Minute * time.Duration(minute)).Unix()

	token := jwt.New(jwt.SigningMethodHS256)
	claims := token.Claims.(jwt.MapClaims)

	claims["jti"] = uuid.NewString()
	claims["authorized"] = true
	claims["user"] = user
	claims["exp"] = expirationTime

	tokenString, err := token.SignedString(mySigningKey)

	if err != nil {
		return JWT, err
	}

	refreshTTL := time.Duration(day) * 24 * time.Hour
	refreshToken := fmt.Sprintf("%x", md5.Sum([]byte(time.Now().String()+user.Email)))

	err = rc.Set(ctx, "refresh:"+refreshToken, user.ID.Hex(), refreshTTL).Err()

	if err != nil {
		return JWT, err
	}

	JWT.AccessToken = tokenString
	JWT.RefreshToken = refreshToken
	JWT.ExpiresIn = expirationTime
	JWT.TokenType = "Bearer"
	JWT.Success = true

	return JWT, nil
}

// GenerateMFA -> generate mfa token
func GenerateMFA(user models.User, rc *redis.Client) (models.JWT, error) {
	var JWT models.JWT
	mfaToken := md5.Sum([]byte(time.Now().String()))
	accessToken := fmt.Sprintf("%x", mfaToken)
	ttl := 60 * time.Second
	id := user.ID.Hex()
	rc.Set(context.TODO(), accessToken, id, ttl)

	JWT.AccessToken = accessToken
	JWT.ExpiresIn = int64(ttl.Seconds())
	JWT.TokenType = "mfa"
	JWT.Success = true

	return JWT, nil
}
