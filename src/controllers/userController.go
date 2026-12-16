package controllers

import (
	"context"
	"crypto/md5"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/sirupsen/logrus"
	passwordValidator "github.com/wagslane/go-password-validator"
	"orlangur.link/services/mini.note/models"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	middlewares "orlangur.link/services/mini.note/handlers"
	"orlangur.link/services/mini.note/helpers"
)

// UserRegisterEndpoint godoc
// @Summary      Register user account
// @Description  Registration user by email and password
// @Tags         User
// @Accept       x-www-form-urlencoded
// @Produce      json
// @Param        email   formData  string true  "Email"
// @Param        password formData  string  true  "Password"
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Router       /users/register [post]
func (c Controller) UserRegisterEndpoint(response http.ResponseWriter, request *http.Request) {
	const minEntropyBits = 60
	var user models.User
	var errors models.Error
	err := request.ParseForm()

	if err != nil {
		errors.Code = 5
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	email := request.PostFormValue("email")
	if email == "" {
		errors.Code = 7
		errors.Message = "Email is required"
		middlewares.ErrorResponse(errors, response)
		return
	}
	password := request.PostFormValue("password")
	err = passwordValidator.Validate(password, minEntropyBits)
	if err != nil {
		errors.Code = 9
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	filter := bson.M{"email": email}
	collection := c.MG.Database("notes").Collection("users")

	err = collection.FindOne(context.TODO(), filter).Decode(&user)

	if err != nil {
		hash := md5.Sum([]byte(password))
		user.ID = primitive.NewObjectID()
		user.Email = email
		user.Password = fmt.Sprintf("%x", hash)
		user.Active = true
		user.CreatedAt = time.Now()
		user.UpdatedAt = time.Now()
		_, err := collection.InsertOne(context.TODO(), user)
		if err != nil {
			errors.Code = 10
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		middlewares.SuccessResponse("User added", response)
	} else {
		errors.Code = 20
		errors.Message = "User " + email + " exist."
		middlewares.ErrorResponse(errors, response)
		return
	}
}

// UserLoginEndpoint godoc
// @Summary      Login user account
// @Description  Authorization user account by email and password
// @Tags         User
// @Accept       x-www-form-urlencoded
// @Produce      json
// @Param        email   formData  string true  "Email"
// @Param        password   formData  string true  "Password"
// @Success      200  {object}  models.JWT "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Router       /users/login [post]
func (c Controller) UserLoginEndpoint(response http.ResponseWriter, request *http.Request) {
	var user models.User
	var errors models.Error
	err := request.ParseForm()

	if err != nil {
		errors.Code = 30
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	email := request.PostFormValue("email")
	password := request.PostFormValue("password")

	filter := bson.M{"email": email}
	collection := c.MG.Database("notes").Collection("users")

	err = collection.FindOne(context.TODO(), filter).Decode(&user)
	if err != nil {
		errors.Code = 40
		errors.Message = "User " + email + " not exist"
		middlewares.ErrorResponse(errors, response)
		return
	}

	filter = bson.M{"email": email, "active": true}
	err = collection.FindOne(context.TODO(), filter).Decode(&user)
	if err != nil {
		errors.Code = 45
		errors.Message = "User " + email + " not active"
		middlewares.ErrorResponse(errors, response)
		return
	}

	hash := fmt.Sprintf("%x", md5.Sum([]byte(password)))
	filter = bson.M{"email": email, "password": hash}
	err = collection.FindOne(context.TODO(), filter).Decode(&user)
	if err != nil {
		errors.Code = 50
		errors.Message = "Password incorrect"
		c.logger.WithFields(logrus.Fields{"errors": errors, "filter": filter}).Error(errors.Message)
		middlewares.ErrorResponse(errors, response)
		return
	}

	if user.Is2FA {
		jwt, err := middlewares.GenerateMFA(user, c.RC)
		if err != nil {
			errors.Code = 52
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		middlewares.SuccessResponseJwt(jwt, response)
	} else {

		jwt, err := middlewares.GenerateJWT(request.Context(), c.RC, user)
		if err != nil {
			errors.Code = 60
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}

		update := bson.M{"$set": bson.M{"authorized_at": time.Now()}}
		_, err = collection.UpdateByID(context.TODO(), user.ID, update)

		if err != nil {
			errors.Code = 70
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		c.logger.WithFields(logrus.Fields{"user": user}).Info("User authorization")
		middlewares.SuccessResponseJwt(jwt, response)
	}
}

// UserLogoutEndpoint godoc
// @Summary User logout
// @Description User logout by system and mark token as revoked
// @Tags User
// @Accept x-www-form-urlencoded
// @Produce json
// @Param 		 refresh_token   formData   string  false  "Refresh Token"
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Security BearerAuth
// @Router       /users/logout [post]
func (c Controller) UserLogoutEndpoint(response http.ResponseWriter, request *http.Request) {
	var errors models.Error

	err := request.ParseForm()

	if err != nil {
		errors.Code = 61
		errors.Message = "Refresh token required" //err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	refreshToken := request.PostFormValue("refresh_token")

	if refreshToken == "" {
		errors.Code = 62
		errors.Message = "Refresh token required"
		middlewares.ErrorResponse(errors, response)
		return
	}

	if claims, ok := middlewares.GetJWTClaims(request.Context()); ok {
		jti, _ := claims["jti"].(string)
		expFloat, _ := claims["exp"].(float64)
		ttl := time.Until(time.Unix(int64(expFloat), 0))
		key := "refresh:" + refreshToken
		claimUserId := claims["user"].(map[string]interface{})["id"].(string)
		userId, _ := c.RC.Get(request.Context(), key).Result()
		if claimUserId == userId {
			c.RC.Del(request.Context(), key)
		}

		if jti != "" && ttl > 0 {
			c.RC.Set(request.Context(), "blacklist:"+jti, "revoked", ttl)
		} else {
			errors.Code = 63
			errors.Message = "Invalid token"
			middlewares.ErrorResponse(errors, response)
			return
		}
	} else {
		errors.Code = 64
		errors.Message = "Invalid token"
		middlewares.ErrorResponse(errors, response)
		return
	}

	middlewares.SuccessResponse("User logout", response)
}

// UserRefreshTokenEndpoint godoc
// @Summary User refresh token
// @Description Get new user token by refresh token
// @Tags User
// @Accept x-www-form-urlencoded
// @Produce json
// @Param 		 refresh_token   formData   string  false  "Refresh Token"
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Router       /users/refresh [post]
func (c Controller) UserRefreshTokenEndpoint(response http.ResponseWriter, request *http.Request) {
	var user models.User
	var errors models.Error

	err := request.ParseForm()

	if err != nil {
		errors.Code = 88
		errors.Message = "Refresh token required" //err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	refreshToken := request.PostFormValue("refresh_token")

	if refreshToken == "" {
		errors.Code = 88
		errors.Message = "Refresh token required" //err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	key := "refresh:" + refreshToken
	userID, err := c.RC.Get(request.Context(), key).Result()
	if err != nil {
		errors.Code = 89
		errors.Message = "Invalid or expired refresh token" //err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	userIDHex, _ := primitive.ObjectIDFromHex(userID)
	c.RC.Del(request.Context(), key)

	//Вызываем пользователя из MongoDB по userIDHex и потом GenerateJWT
	collection := c.MG.Database("notes").Collection("users")
	filter := bson.M{"_id": userIDHex, "active": true}
	err = collection.FindOne(context.TODO(), filter).Decode(&user)
	if err != nil {
		errors.Code = 81
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	jwt, err := middlewares.GenerateJWT(request.Context(), c.RC, user)
	if err != nil {
		errors.Code = 82
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	update := bson.M{"$set": bson.M{"authorized_at": time.Now()}}
	_, err = collection.UpdateByID(context.TODO(), user.ID, update)

	if err != nil {
		errors.Code = 86
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	c.logger.WithFields(logrus.Fields{"user": user}).Info("User authorization with refresh token")
	middlewares.SuccessResponseJwt(jwt, response)
}

// UserForgotEndpoint godoc
// @Summary      Forgot user password
// @Description  Recovery user password by email
// @Tags         User
// @Accept       x-www-form-urlencoded
// @Produce      json
// @Param        email           formData   string  false  "Email"
// @Param 		 restore_token   formData   string  false  "Restore Token"
// @Param		 password        formData   string  false  "New password"
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Router       /users/forgot [post]
func (c Controller) UserForgotEndpoint(response http.ResponseWriter, request *http.Request) {
	var errors models.Error
	var user models.User
	var obj interface{}
	err := request.ParseForm()
	if err != nil {
		errors.Code = 71
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	email := request.PostFormValue("email")
	restoreToken := request.PostFormValue("restore_token")
	newPassword := request.PostFormValue("password")
	responseMessage := ""

	collection := c.MG.Database("notes").Collection("users")
	if (email != "" && restoreToken != "" && newPassword != "") || (newPassword != "" && restoreToken != "") {
		filter := bson.M{"restore_token": restoreToken}
		err := collection.FindOne(context.TODO(), filter).Decode(&user)
		if err != nil {
			errors.Code = 73
			errors.Message = "Restore Token incorrect please try again"
			middlewares.ErrorResponse(errors, response)
			return
		}
		hash := fmt.Sprintf("%x", md5.Sum([]byte(newPassword)))
		update := bson.M{"$set": bson.M{"password": hash, "restore_token": "", "is_2fa": false}}
		_, err = collection.UpdateByID(context.TODO(), user.ID, update)
		if err != nil {
			errors.Code = 74
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		responseMessage = "Update password success"
	} else if email != "" {
		restoreToken = helpers.RandomHash("")

		locale := helpers.LocaleFromRequest(request)
		data := models.RecoveryPasswordData{
			Name:        user.Name,
			RecoveryURL: fmt.Sprintf("%s/forgot/?token=%s", middlewares.DotEnvVariable("HOST", "http://localhost:9077"), restoreToken),
		}
		rendered, err := helpers.RecoveryPasswordData(locale, data)
		if err != nil {
			errors.Code = 78
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		filter := bson.M{"email": email}
		update := bson.M{"$set": bson.M{"restore_token": restoreToken}}
		err = collection.FindOneAndUpdate(context.TODO(), filter, update).Decode(&user)
		if err != nil {
			errors.Code = 75
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		err = helpers.Mail([]string{email}, rendered.Subject, rendered.Body)
		if err != nil {
			errors.Code = 76
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		responseMessage = "Restore Token send to email address"
	} else {
		errors.Code = 72
		errors.Message = "Fields not be empty"
		middlewares.ErrorResponse(errors, response)
		return
	}
	if flag.Lookup("test.v") == nil {
		obj = struct {
			//Token   string `json:"token"`
			Message string `json:"message"`
		}{
			//Token:   restoreToken,
			Message: responseMessage,
		}
	} else {
		obj = struct {
			Token   string `json:"token"`
			Message string `json:"message"`
		}{
			Token:   restoreToken,
			Message: responseMessage,
		}
	}
	middlewares.SuccessResponse(obj, response)
}

// UserCheckByEmailEndpoint godoc
// @Summary      User check
// @Description  Check exist user by email
// @Tags         User
// @Produce      json
// @Param        email           formData   string  false  "Email"
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Router       /users/check [post]
func (c Controller) UserCheckByEmailEndpoint(response http.ResponseWriter, request *http.Request) {
	var user models.User
	var errors models.Error
	err := request.ParseForm()
	if err != nil {
		errors.Code = 160
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	email := request.PostFormValue("email")
	collection := c.MG.Database("notes").Collection("users")
	if email != "" {
		filter := bson.M{"email": email}
		err = collection.FindOne(context.TODO(), filter).Decode(&user)
		if err != nil {
			errors.Code = 40
			errors.Message = "User " + email + " not exist"
			middlewares.ErrorResponse(errors, response)
			return
		}
	} else {
		errors.Code = 77
		errors.Message = "Fields not empty"
		middlewares.ErrorResponse(errors, response)
		return
	}
	success := "User " + email + " exists"
	middlewares.SuccessResponse(success, response)
}

// UserProfileReadEndpoint godoc
// @Summary      User profile
// @Description  View user profile information
// @Tags         User
// @Produce      json
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Security BearerAuth
// @Router       /users/profile [get]
func (c Controller) UserProfileReadEndpoint(response http.ResponseWriter, request *http.Request) {
	var user models.User
	var errors models.Error
	userID, err := helpers.GetUserID(request.Context())
	if err != nil {
		errors.Code = 79
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	collection := c.MG.Database("notes").Collection("users")
	filter := bson.M{"_id": userID, "active": true}
	err = collection.FindOne(context.TODO(), filter).Decode(&user)
	if err != nil {
		errors.Code = 80
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	middlewares.SuccessResponse(user, response)
}

// UserProfileUpdateEndpoint godoc
// @Summary      User update
// @Description  Update user profile information
// @Tags         User
// @Accept       x-www-form-urlencoded
// @Produce      json
// @Param        name   formData  string false  "Name"
// @Param        avatar   formData  file false  "Avatar"
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Security BearerAuth
// @Router       /users/profile [put]
func (c Controller) UserProfileUpdateEndpoint(response http.ResponseWriter, request *http.Request) {
	var errors models.Error
	var user models.User
	//data := bson.M{}
	if err := request.ParseMultipartForm(32 << 20); err != nil {
		errors.Code = 85
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	userID, err := helpers.GetUserID(request.Context())
	if err != nil {
		errors.Code = 90
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	collection := c.MG.Database("notes").Collection("users")
	filter := bson.M{"_id": userID, "active": true}
	err = collection.FindOne(context.TODO(), filter).Decode(&user)
	if err != nil {
		errors.Code = 83
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	avatar, handler, err := request.FormFile("avatar")
	if err == nil {
		path, err := helpers.UploadAvatar(avatar, handler, request.Context())
		defer func() {
			if err := avatar.Close(); err != nil {
				errors.Code = 84
				errors.Message = err.Error()
				middlewares.ErrorResponse(errors, response)
				return
			}
		}()
		if err != nil {
			errors.Code = 87
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		user.Avatar = path
	}
	for key, value := range request.PostForm {
		if value[0] != "" {
			err = helpers.SetField(&user, key, value[0])
			if err != nil {
				log.Println(err)
			}
		}
	}

	user.UpdatedAt = time.Now()
	user.ID = userID

	update := bson.M{"$set": user}
	_, err = collection.UpdateByID(context.TODO(), userID, update)
	if err != nil {
		errors.Code = 100
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	middlewares.SuccessResponse("User updated", response)
}

// UserProfileDeleteEndpoint godoc
// @Summary      User delete
// @Description  Delete user profile and notes information
// @Tags         User
// @Accept       x-www-form-urlencoded
// @Produce      json
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Security BearerAuth
// @Router       /users/profile [delete]
func (c Controller) UserProfileDeleteEndpoint(response http.ResponseWriter, request *http.Request) {
	var errors models.Error
	userID, err := helpers.GetUserID(request.Context())
	if err != nil {
		errors.Code = 120
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	filter := bson.M{"_id": userID}
	collection := c.MG.Database("notes").Collection("users")
	_, err = collection.DeleteOne(context.TODO(), filter)
	if err != nil {
		errors.Code = 120
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	filter = bson.M{"user_id": userID}
	collection = c.MG.Database("notes").Collection("notes")
	_, err = collection.DeleteMany(context.TODO(), filter)
	if err != nil {
		errors.Code = 120
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	collection = c.MG.Database("notes").Collection("categories")
	_, err = collection.DeleteMany(context.TODO(), filter)
	if err != nil {
		errors.Code = 125
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	middlewares.SuccessResponse("User and notes deleted", response)
}

// UserPasswordUpdateEndpoint godoc
// @Summary      User password
// @Description  Update user password for authorization
// @Tags         User
// @Accept       x-www-form-urlencoded
// @Produce      json
// @Param        password   formData  string true  "Password"
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Security BearerAuth
// @Router       /users/password [put]
func (c Controller) UserPasswordUpdateEndpoint(response http.ResponseWriter, request *http.Request) {
	const minEntropyBits = 60
	var errors models.Error
	err := request.ParseForm()
	if err != nil {
		errors.Code = 130
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	password := request.PostFormValue("password")
	err = passwordValidator.Validate(password, minEntropyBits)
	if err != nil {
		errors.Code = 132
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	userID, err := helpers.GetUserID(request.Context())
	if err != nil {
		errors.Code = 140
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	hash := fmt.Sprintf("%x", md5.Sum([]byte(password)))
	collection := c.MG.Database("notes").Collection("users")
	update := bson.M{"$set": bson.M{"password": hash}}
	_, err = collection.UpdateByID(context.TODO(), userID, update)
	if err != nil {
		errors.Code = 150
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	middlewares.SuccessResponse("Update password success", response)
}

// User2FAEnableEndpoint godoc
// @Summary      User 2FA
// @Description  Enable/Disable user 2FA
// @Tags         User
// @Accept       x-www-form-urlencoded
// @Produce      json
// @Param        status   formData  boolean true  "Status"
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Security BearerAuth
// @Router       /users/tfa [put]
func (c Controller) User2FAEnableEndpoint(response http.ResponseWriter, request *http.Request) {
	var errors models.Error
	var user models.User
	err := request.ParseForm()
	if err != nil {
		errors.Code = 152
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	userID, err := helpers.GetUserID(request.Context())
	if err != nil {
		errors.Code = 154
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	collection := c.MG.Database("notes").Collection("users")
	filter := bson.M{"_id": userID, "active": true}
	err = collection.FindOne(context.TODO(), filter).Decode(&user)
	if err != nil {
		errors.Code = 156
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	status := request.PostFormValue("status")
	bStatus, _ := strconv.ParseBool(status)
	if bStatus && !user.Is2FA {
		key, err := totp.Generate(totp.GenerateOpts{
			Issuer:      "MiniNoteApp",
			AccountName: user.Email,
		})
		if err != nil {
			errors.Code = 158
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		secret := key.Secret()
		user.Is2FA = true
		user.SecretOTP = secret
		update := bson.M{"$set": user}
		_, err = collection.UpdateByID(context.TODO(), userID, update)
		if err != nil {
			errors.Code = 162
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		data := struct {
			Message string `json:"msg"`
			URL     string `json:"url"`
		}{
			Message: "2FA enabled",
			URL:     key.URL(),
		}
		middlewares.SuccessResponse(data, response)
	}
	if !bStatus && user.Is2FA {
		user.Is2FA = false
		user.SecretOTP = ""
		update := bson.M{"$set": user}
		_, err = collection.UpdateByID(context.TODO(), userID, update)
		if err != nil {
			errors.Code = 164
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		middlewares.SuccessResponse("2FA disabled", response)
	}
}

// User2FAVerifyEndpoint godoc
// @Summary      User 2FA
// @Description  Use token and code for 2FA
// @Tags         User
// @Accept       x-www-form-urlencoded
// @Produce      json
// @Param        token   formData  string true  "MFA Token"
// @Param        code   formData  string true  "2FA Code"
// @Success      200  {object}  models.UniversalDTO "ok"
// @Failure      400  {object}  models.UniversalDTO "error"
// @Failure      404  {object}  models.UniversalDTO "error"
// @Failure      500  {object}  models.UniversalDTO "error"
// @Router       /users/otp [post]
func (c Controller) User2FAVerifyEndpoint(response http.ResponseWriter, request *http.Request) {
	var errors models.Error
	var user models.User
	err := request.ParseForm()
	if err != nil {
		errors.Code = 171
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}

	token := request.PostFormValue("token")
	code := request.PostFormValue("code")
	record := c.RC.Get(context.TODO(), token)

	collection := c.MG.Database("notes").Collection("users")
	id, _ := primitive.ObjectIDFromHex(record.Val())
	filter := bson.M{"_id": id, "active": true}
	err = collection.FindOne(context.TODO(), filter).Decode(&user)
	if err != nil {
		errors.Code = 173
		errors.Message = err.Error()
		middlewares.ErrorResponse(errors, response)
		return
	}
	if totp.Validate(code, user.SecretOTP) {
		jwt, err := middlewares.GenerateJWT(request.Context(), c.RC, user)
		if err != nil {
			errors.Code = 176
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}

		update := bson.M{"$set": bson.M{"authorized_at": time.Now()}}
		_, err = collection.UpdateByID(context.TODO(), user.ID, update)

		if err != nil {
			errors.Code = 178
			errors.Message = err.Error()
			middlewares.ErrorResponse(errors, response)
			return
		}
		c.logger.WithFields(logrus.Fields{"user": user}).Info("User authorization")
		middlewares.SuccessResponseJwt(jwt, response)
	} else {
		errors.Code = 182
		errors.Message = "Incorrect otp code"
		middlewares.ErrorResponse(errors, response)
	}
}
