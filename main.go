package main

import (
	"embed"
	"flag"
	"html/template"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed templates/*.html
var templateFS embed.FS

var tmpl = template.Must(template.ParseFS(templateFS, "templates/*.html"))

const (
	maxNameLen     = 64
	minPasswordLen = 8
	maxPasswordLen = 72 // bcrypt の上限
	maxItemLen     = 100
)

type App struct {
	db     *DB
	secure bool // Cookie に Secure を付けるか（HTTPS 運用時）
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dbPath := flag.String("db", "buylist.db", "SQLite database path")
	secure := flag.Bool("secure", false, "set Secure flag on cookies (use behind HTTPS)")
	backup := flag.Bool("backup", false, "write a consistent snapshot of the database to stdout and exit")
	flag.Parse()

	db, err := openDB(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if *backup {
		if err := db.backup(os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}

	go func() {
		for {
			if err := db.deleteExpiredSessions(); err != nil {
				log.Print(err)
			}
			time.Sleep(time.Hour)
		}
	}()

	app := &App{db: db, secure: *secure}
	log.Printf("listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, app.routes()))
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.requireUser(a.index))
	mux.HandleFunc("GET /login", a.loginPage)
	mux.HandleFunc("POST /login", a.login)
	mux.HandleFunc("GET /signup", a.signupPage)
	mux.HandleFunc("POST /signup", a.signup)
	mux.HandleFunc("POST /logout", a.logout)
	mux.HandleFunc("POST /items", a.requireUser(a.addItem))
	mux.HandleFunc("PATCH /items/{id}", a.requireUser(a.updateItem))
	mux.HandleFunc("DELETE /items/{id}", a.requireUser(a.deleteItem))
	return http.NewCrossOriginProtection().Handler(mux)
}

func render(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Print(err)
	}
}

func serverError(w http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

// --- 認証 ---

type authPage struct {
	Signup bool
	Name   string
	Error  string
}

func (a *App) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.currentUser(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	render(w, http.StatusOK, "login.html", authPage{})
}

func (a *App) signupPage(w http.ResponseWriter, r *http.Request) {
	render(w, http.StatusOK, "login.html", authPage{Signup: true})
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	pw := r.PostFormValue("password")
	id, hash, err := a.db.userByName(name)
	if err != nil || !checkPassword(hash, pw) {
		render(w, http.StatusUnauthorized, "login.html", authPage{Name: name, Error: "Incorrect username or password."})
		return
	}
	if err := a.startSession(w, id); err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) signup(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	pw := r.PostFormValue("password")
	fail := func(msg string) {
		render(w, http.StatusBadRequest, "login.html", authPage{Signup: true, Name: name, Error: msg})
	}
	switch {
	case name == "" || utf8.RuneCountInString(name) > maxNameLen:
		fail("Username must be 1-64 characters.")
		return
	case len(pw) < minPasswordLen || len(pw) > maxPasswordLen:
		fail("Password must be 8-72 bytes.")
		return
	}
	hash, err := hashPassword(pw)
	if err != nil {
		serverError(w, err)
		return
	}
	id, err := a.db.createUser(name, hash)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fail("That username is already taken.")
			return
		}
		serverError(w, err)
		return
	}
	if err := a.startSession(w, id); err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	a.endSession(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// --- 買い物リスト ---

type indexPage struct {
	Need, NoNeed []Item
}

func (a *App) index(w http.ResponseWriter, r *http.Request) {
	items, err := a.db.items(userID(r))
	if err != nil {
		serverError(w, err)
		return
	}
	var p indexPage
	for _, it := range items {
		if it.Needed {
			p.Need = append(p.Need, it)
		} else {
			p.NoNeed = append(p.NoNeed, it)
		}
	}
	render(w, http.StatusOK, "index.html", p)
}

func (a *App) addItem(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	if name != "" && utf8.RuneCountInString(name) <= maxItemLen {
		if err := a.db.addItem(userID(r), name); err != nil {
			serverError(w, err)
			return
		}
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) updateItem(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var needed bool
	switch r.PostFormValue("needed") {
	case "1":
		needed = true
	case "0":
	default:
		http.Error(w, "needed must be 0 or 1", http.StatusBadRequest)
		return
	}
	ok, err := a.db.setNeeded(userID(r), id, needed)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) deleteItem(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ok, err := a.db.deleteItem(userID(r), id)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
