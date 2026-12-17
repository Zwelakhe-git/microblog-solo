package handlers

import (
	"auth_service/internal/apperr"
	"auth_service/internal/auth"
	"auth_service/internal/database"
	"auth_service/internal/httpx"
	"auth_service/internal/limiter"
	"auth_service/internal/models"
	"auth_service/internal/reqctx"
	"auth_service/internal/store"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	minLoginLength = 5
	maxLoginLength = 20
	minPassLength = 3
	maxPassLength = 15
)
var (
	loginStart = regexp.MustCompile(`^[A-Za-z]`)
	loginBody = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9!._]{4,19}$`)
	hasDigit = regexp.MustCompile(`[0-9]`)
	hasLetter = regexp.MustCompile(`[A-Za-z]`)
	loginSpecialSymbols = regexp.MustCompile("[.!_]")
	passBody = regexp.MustCompile(`^[A-Za-z0-9_.!?&%@$]{3,15}$`)
	passSpecialSymbols = regexp.MustCompile(`[_.!?&%@$]`)
)

func loginValid(login string) bool {
	
	if !loginBody.MatchString(login){
		return false
	}
	return true
}

func passwordValid(pass string) bool {
	
	if !passBody.MatchString(pass) {
		return false
	}
	return true
}
func RegisterUser(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		Username string `json:"username"`
		Login string `json:"login"`
		Password string `json:"password"`
		Bio *string `json:"bio"`
		Location *string `json:"location"`
	}
	var avatarUrl *string
	var hashedPassword string
	var err error
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		return apperr.BadRequest("Invalid JSON")
	}
	if !loginValid(input.Login){
		return apperr.BadRequest("Invalid login")
	} else if !passwordValid(input.Password) {
		return apperr.BadRequest("Invalid password")
	}
	hashedPassword, err = auth.HashPassword(input.Password)
	
	if err != nil {
		return apperr.Internal(err)
	}

	user, err := store.CreateUser(r.Context(), input.Username,input.Login,hashedPassword,avatarUrl,input.Bio,input.Location)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr){
			if pgErr.Code == "23505" {
				var col string = "username"
				if strings.Contains(pgErr.ConstraintName, "login") {
					col = "login"
				}
				return apperr.Conflict(fmt.Sprintf("%s already taken", col))
			}
			
		}
		return apperr.Internal(err)
	}

	return httpx.WriteJSON(w, http.StatusCreated, user)
}

func Login(w http.ResponseWriter, r *http.Request) error{
	var input struct {
		Login string `json:"login"`
		Password string `json:"password"`
	}

	var output struct {
		Token string `json:"access_token"`
		TokenType string `json:"token_type"`
		ExpiresIn int `json:"expires_in"`
		User struct {
			ID uuid.UUID `json:"id"`
			Username string `json:"username"`
			Role models.Role `json:"role"`
		} `json:"user"`
	}

	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		return apperr.BadRequest("Invalid JSON")
	}
	allow, ttl, err := limiter.AllowLogin(r.Context(), input.Login)
	if err != nil{
		return apperr.Dependency(err.Error())
	} else if !allow {
		w.Header().Set("Retry-After", fmt.Sprintf("%d", int(math.Ceil(ttl.Seconds()))))
		return apperr.RequestRate("Too many login attempts")
	}
	var storedPassword string
	var status models.ContentStatus
	sql := "SELECT u.id, p.username, u.role, u.status, u.password_hash FROM auth.users u JOIN profile.profiles p USING (id) WHERE u.login = $1"
	err = database.Pool.QueryRow(r.Context(), sql, input.Login).Scan(&output.User.ID,&output.User.Username,&output.User.Role,&status,&storedPassword)
	if errors.Is(err, pgx.ErrNoRows){
        return apperr.NotAuthorized("unauthorized")
    }
	if err != nil {
		return apperr.Internal(err)
	}
	
	match, err := auth.VerifyPassword(input.Password, storedPassword)
	if err != nil || !match {
		limiter.IncreaseFailedLoginAttempts(r.Context(), input.Login)
		return apperr.NotAuthorized("unauthorized")
	}
	if status != models.StatusActive {
		if status == models.StatusBanned {
			return apperr.Forbidden("Account not allowed")
		}
		return apperr.NotAuthorized("unauthorized")
	}
	if err := limiter.ResetLoginLimitCounter(r.Context(), input.Login); err != nil {
		return apperr.Dependency(err.Error())
	}

	token, ttl, err := auth.CreateToken(output.User.ID)

	if err != nil {
		return apperr.Internal(err)
	}
	output.Token = token
	output.TokenType = "Bearer"
	output.ExpiresIn = int(ttl / time.Second)

	return httpx.WriteJSON(w, http.StatusOK, output)
}

func Logout(w http.ResponseWriter, r *http.Request) error {
	token := reqctx.Token(r.Context())
	if token == nil {
		return apperr.NotAuthorized("login required")
	}
	if err := auth.InvalidateToken(r.Context(), *token); err != nil {
		return apperr.Internal(err)
	}

	w.WriteHeader(http.StatusNoContent)
	return nil
}