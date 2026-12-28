package server

import (
	"errors"
	"net/http"

	"github.com/tyesty/doggofon/internal/auth"
)

// changes are the requests that only admins may make. Everybody else can
// watch, start and end recordings, sort them, and call the dog.
var changes = []string{
	"PUT /api/settings", "GET /api/stats", "PUT /api/clip-span",
	"PUT /api/reactions/{kind}", "PUT /api/states", "PUT /api/soothe", "PUT /api/training",
	"POST /api/voices", "DELETE /api/voices/{voice}",
	"POST /api/cameras", "PUT /api/cameras/{id}", "DELETE /api/cameras/{id}", "GET /api/cameras/{id}/link",
	"POST /api/cameras/{id}/places", "DELETE /api/cameras/{id}/places/{place}",
	"DELETE /api/sessions/{id}", "DELETE /api/sessions",
	"GET /api/tokens", "POST /api/tokens", "DELETE /api/tokens/{id}",
	"GET /api/people", "POST /api/people", "PUT /api/people/{id}", "POST /api/people/{id}/link", "DELETE /api/people/{id}",
	"GET /api/push", "POST /api/push/join", "POST /api/push/test",
	"GET /api/servers", "GET /api/servers/joining", "PUT /api/servers/joining", "PUT /api/servers/{id}", "DELETE /api/servers/{id}",
}

// adminsOnly refuses changes by everybody else.
func (s *Server) adminsOnly(next http.Handler) http.Handler {
	match := http.NewServeMux()
	for _, c := range changes {
		match.HandleFunc(c, func(http.ResponseWriter, *http.Request) {})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := match.Handler(r); pattern != "" && !s.admin(r) {
			fail(w, http.StatusForbidden, "admin_required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) peopleRoutes(mux *http.ServeMux) {
	a := s.opt.Auth
	with := func(f func(r *http.Request, by *auth.User) (any, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			out, err := f(r, a.User(r))
			var p auth.Problem
			switch {
			case errors.As(err, &p):
				fail(w, http.StatusBadRequest, string(p))
			case err != nil:
				failErr(w, err)
			case out == nil:
				w.WriteHeader(http.StatusNoContent)
			default:
				reply(w, out)
			}
		}
	}
	link := func(url string, err error) (any, error) { return map[string]string{"link": url}, err }
	mux.HandleFunc("GET /api/people", with(func(_ *http.Request, by *auth.User) (any, error) { return a.People(by) }))
	mux.HandleFunc("POST /api/people/{id}/link", with(func(r *http.Request, _ *auth.User) (any, error) { return link(a.Relink(r.PathValue("id"))) }))
	mux.HandleFunc("DELETE /api/people/{id}", with(func(r *http.Request, by *auth.User) (any, error) { return nil, a.Remove(by, r.PathValue("id")) }))
	mux.HandleFunc("POST /api/people", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name  string
			Admin bool
		}
		if decode(w, r, &in) {
			with(func(*http.Request, *auth.User) (any, error) { return link(a.Invite(in.Name, in.Admin)) })(w, r)
		}
	})
	mux.HandleFunc("PUT /api/people/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Admin bool }
		if decode(w, r, &in) {
			with(func(r *http.Request, by *auth.User) (any, error) {
				return nil, a.SetAdmin(by, r.PathValue("id"), in.Admin)
			})(w, r)
		}
	})
}
