package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"optitrack/internal/models"
	"optitrack/internal/repository"
)

type ctxKey string

const (
	sessionCookieName        = "optitrack_session"
	userContextKey    ctxKey = "optitrack_user"
)

// WithUser adjunta el usuario autenticado al contexto de la petición.
func WithUser(ctx context.Context, u *models.Usuario) context.Context {
	return context.WithValue(ctx, userContextKey, u)
}

// CurrentUser devuelve el usuario autenticado o nil si es Operador anónimo.
func CurrentUser(r *http.Request) *models.Usuario {
	u, _ := r.Context().Value(userContextKey).(*models.Usuario)
	return u
}

// AuthHandler gestiona autenticación, sesiones, roles y administración de usuarios.
type AuthHandler struct {
	repo *repository.Repository
	tmpl *template.Template
}

// NewAuthHandler construye el handler de autenticación y usuarios.
func NewAuthHandler(repo *repository.Repository, tmpl *template.Template) *AuthHandler {
	return &AuthHandler{repo: repo, tmpl: tmpl}
}

// EnsureDefaultUsers siembra las 4 cuentas iniciales si no existen aún en la base de datos.
func (h *AuthHandler) EnsureDefaultUsers(ctx context.Context) error {
	defaults := []struct {
		username, nombre, rol, pass string
	}{
		{"admin", "Administrador", "admin", "optibelt"},
		{"jefe", "Jefe de Producción", "jefe_produccion", "optibelt"},
		{"lider", "Team Leader", "lider", "optibelt"},
		{"mantto", "Técnico Mantenimiento", "mantenimiento", "optibelt"},
	}
	for _, d := range defaults {
		if _, err := h.repo.GetUsuarioByUsername(ctx, d.username); err == nil {
			continue
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(d.pass), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if err := h.repo.CreateUsuario(ctx, models.Usuario{
			Username:     d.username,
			Nombre:       d.nombre,
			Rol:          d.rol,
			PasswordHash: string(hash),
			Activo:       true,
		}); err != nil {
			return err
		}
	}
	return nil
}

// AttachUser lee la cookie de sesión y adjunta el usuario al contexto si la sesión es válida.
func (h *AuthHandler) AttachUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookieName)
		if err == nil && strings.TrimSpace(c.Value) != "" {
			if u, err := h.repo.GetUsuarioBySessionToken(r.Context(), strings.TrimSpace(c.Value)); err == nil && u != nil {
				r = r.WithContext(WithUser(r.Context(), u))
			}
		}
		next.ServeHTTP(w, r)
	})
}

// RequireRoles protege una ruta permitiendo solo los roles indicados.
func (h *AuthHandler) RequireRoles(roles ...string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		allowed[role] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := CurrentUser(r)
			if u == nil {
				nextURL := r.URL.RequestURI()
				http.Redirect(w, r, "/login?next="+url.QueryEscape(nextURL), http.StatusSeeOther)
				return
			}
			if _, ok := allowed[u.Rol]; !ok {
				switch u.Rol {
				case "mantenimiento":
					http.Redirect(w, r, "/paros", http.StatusSeeOther)
					return
				case "lider":
					http.Redirect(w, r, "/pase-lista", http.StatusSeeOther)
					return
				}
				http.Error(w, "No tienes permiso para acceder a esta sección.", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func safeNextURL(raw string, rol string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		return raw
	}
	switch rol {
	case "mantenimiento":
		return "/paros"
	case "lider":
		return "/pase-lista"
	default:
		return "/"
	}
}

// ServeLogin muestra la pantalla de inicio de sesión.
func (h *AuthHandler) ServeLogin(w http.ResponseWriter, r *http.Request) {
	nextURL := strings.TrimSpace(r.URL.Query().Get("next"))
	if u := CurrentUser(r); u != nil {
		http.Redirect(w, r, safeNextURL(nextURL, u.Rol), http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.tmpl.ExecuteTemplate(w, "login.html", struct {
		Next     string
		ErrorMsg string
		Username string
	}{Next: nextURL})
}

// PostLogin valida credenciales y crea una cookie de sesión de 7 días.
func (h *AuthHandler) PostLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	nextURL := strings.TrimSpace(r.FormValue("next"))

	renderErr := func(msg string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_ = h.tmpl.ExecuteTemplate(w, "login.html", struct {
			Next     string
			ErrorMsg string
			Username string
		}{Next: nextURL, ErrorMsg: msg, Username: username})
	}

	u, err := h.repo.GetUsuarioByUsername(r.Context(), username)
	if err != nil {
		renderErr("Usuario o contraseña incorrectos.")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		renderErr("Usuario o contraseña incorrectos.")
		return
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		http.Error(w, "Error generando sesión", http.StatusInternalServerError)
		return
	}
	token := hex.EncodeToString(buf)
	expires := time.Now().Add(7 * 24 * time.Hour)
	if err := h.repo.CreateSesion(r.Context(), token, u.ID, expires); err != nil {
		http.Error(w, "Error guardando sesión", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, safeNextURL(nextURL, u.Rol), http.StatusSeeOther)
}

// Logout cierra la sesión actual y redirige a /login.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = h.repo.DeleteSesion(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ServeUsuarios lista y administra cuentas de Mantenimiento y Líder (solo rol 'lider').
func (h *AuthHandler) ServeUsuarios(w http.ResponseWriter, r *http.Request) {
	h.renderUsuarios(w, r, "", "")
}

func (h *AuthHandler) renderUsuarios(w http.ResponseWriter, r *http.Request, flash, errMsg string) {
	users, err := h.repo.ListUsuarios(r.Context())
	if err != nil {
		http.Error(w, "Error cargando usuarios: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.tmpl.ExecuteTemplate(w, "usuarios.html", struct {
		Usuarios     []models.Usuario
		CurrentUser  *models.Usuario
		MensajeFlash string
		ErrorMsg     string
	}{
		Usuarios:     users,
		CurrentUser:  CurrentUser(r),
		MensajeFlash: flash,
		ErrorMsg:     errMsg,
	})
}

// CreateUsuario crea una nueva cuenta de Mantenimiento o Líder.
func (h *AuthHandler) CreateUsuario(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	nombre := strings.TrimSpace(r.FormValue("nombre"))
	rol := strings.TrimSpace(r.FormValue("rol"))
	password := r.FormValue("password")

	if username == "" || nombre == "" || len(password) < 4 || (rol != "mantenimiento" && rol != "lider" && rol != "jefe_produccion" && rol != "admin") {
		h.renderUsuarios(w, r, "", "Completa usuario, nombre, rol válido y contraseña (mínimo 4 caracteres).")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		h.renderUsuarios(w, r, "", "Error encriptando contraseña.")
		return
	}
	if err := h.repo.CreateUsuario(r.Context(), models.Usuario{
		Username:     username,
		Nombre:       nombre,
		Rol:          rol,
		PasswordHash: string(hash),
		Activo:       true,
	}); err != nil {
		h.renderUsuarios(w, r, "", "No se pudo crear el usuario (¿ya existe?): "+err.Error())
		return
	}
	h.renderUsuarios(w, r, "Usuario "+username+" creado correctamente.", "")
}

// DeleteUsuario elimina una cuenta de usuario (evitando borrarse a sí mismo).
func (h *AuthHandler) DeleteUsuario(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "ID inválido", http.StatusBadRequest)
		return
	}
	if u := CurrentUser(r); u != nil && u.ID == id {
		h.renderUsuarios(w, r, "", "No puedes eliminar tu propia sesión activa.")
		return
	}
	if err := h.repo.DeleteUsuario(r.Context(), id); err != nil {
		h.renderUsuarios(w, r, "", "Error eliminando usuario: "+err.Error())
		return
	}
	h.renderUsuarios(w, r, "Usuario eliminado.", "")
}
