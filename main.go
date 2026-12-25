package main

import (
	"bufio"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

var (
	mediaRoot  string
	moviesRoot string
	port       string
	dataDir    string
	db         *sql.DB
)

var translations = map[string]map[string]string{
	"de": {
		"nav.shows": "Serien", "nav.profile": "Profil", "nav.admin": "Admin", "nav.logout": "Logout",
		"home.title": "Meine Serien", "home.empty": "Keine Serien gefunden.", "home.no_cover": "Kein Cover",
		"home.movies_title": "Meine Filme", "home.movies_empty": "Keine Filme gefunden.",
		"show.back": "Zurück zur Übersicht", "show.no_cover": "Kein Cover", "show.no_overview": "Keine Beschreibung verfügbar.",
		"show.watched": "Gesehen", "show.play": "Abspielen", "play.back": "Zurück",
		"play.unsupported": "Dein Browser unterstützt dieses Videoformat nicht.",
		"login.title": "Anmeldung", "login.username": "Benutzername", "login.password": "Passwort",
		"login.submit": "Einloggen", "login.error": "Falscher Benutzername oder Passwort.",
		"profile.title": "Mein Profil", "profile.logged_in_as": "Angemeldet als",
		"profile.change_password": "Passwort ändern", "profile.old_password": "Aktuelles Passwort",
		"profile.new_password": "Neues Passwort", "profile.confirm_password": "Neues Passwort bestätigen",
		"profile.save_password": "Passwort speichern", "profile.password_changed": "Passwort erfolgreich geändert.",
		"profile.password_wrong": "Aktuelles Passwort ist falsch.", "profile.password_mismatch": "Neue Passwörter stimmen nicht überein.",
		"profile.password_short": "Neues Passwort muss mindestens 4 Zeichen haben.",
		"admin.title": "Admin Panel", "admin.settings": "Metadaten Einstellungen", "admin.language": "Sprache",
		"admin.tmdb_key": "TMDB API-Key (optional)", "admin.tmdb_placeholder": "Leer = TVMaze / nur Titel",
		"admin.tmdb_help": "Mit TMDB-Key gibt es Cover+Beschreibung auch für Filme.",
		"admin.save_settings": "Speichern", "admin.create_user": "Neuen Nutzer anlegen",
		"admin.create_user_btn": "User erstellen", "admin.user_exists": "Benutzername existiert bereits!",
		"admin.users": "Registrierte Nutzer", "admin.role_admin": "Admin",
	},
	"en": {
		"nav.shows": "Shows", "nav.profile": "Profile", "nav.admin": "Admin", "nav.logout": "Logout",
		"home.title": "My Shows", "home.empty": "No shows found.", "home.no_cover": "No cover",
		"home.movies_title": "My Movies", "home.movies_empty": "No movies found.",
		"show.back": "Back to overview", "show.no_cover": "No cover", "show.no_overview": "No description available.",
		"show.watched": "Watched", "show.play": "Play", "play.back": "Back",
		"play.unsupported": "Your browser does not support this video format.",
		"login.title": "Sign in", "login.username": "Username", "login.password": "Password",
		"login.submit": "Log in", "login.error": "Invalid username or password.",
		"profile.title": "My Profile", "profile.logged_in_as": "Signed in as",
		"profile.change_password": "Change password", "profile.old_password": "Current password",
		"profile.new_password": "New password", "profile.confirm_password": "Confirm new password",
		"profile.save_password": "Save password", "profile.password_changed": "Password changed successfully.",
		"profile.password_wrong": "Current password is incorrect.", "profile.password_mismatch": "New passwords do not match.",
		"profile.password_short": "New password must be at least 4 characters.",
		"admin.title": "Admin Panel", "admin.settings": "Metadata settings", "admin.language": "Language",
		"admin.tmdb_key": "TMDB API key (optional)", "admin.tmdb_placeholder": "Empty = TVMaze / title only",
		"admin.tmdb_help": "With TMDB key you also get movie posters + descriptions.",
		"admin.save_settings": "Save", "admin.create_user": "Create new user",
		"admin.create_user_btn": "Create user", "admin.user_exists": "Username already exists!",
		"admin.users": "Registered users", "admin.role_admin": "Admin",
	},
}

func Translate(lang, key string) string {
	if m, ok := translations[lang]; ok {
		if v, ok := m[key]; ok { return v }
	}
	if v, ok := translations["en"][key]; ok { return v }
	return key
}

type User struct{ Username string; IsAdmin bool }
type Metadata struct {
	IMDBID, Name, Overview, PosterURL, Language, Type string
	TMDBID int
}
type TVMazeImage struct{ Original string `json:"original"` }
type TVMazeExternals struct{ IMDB string `json:"imdb"` }
type TVMazeShow struct {
	Name string `json:"name"`; Summary string `json:"summary"`
	Image TVMazeImage `json:"image"`; Externals TVMazeExternals `json:"externals"`
}
type TMDBResult struct {
	ID int `json:"id"`; Title, Name, Overview, PosterPath string
}
type TMDBSearchResponse struct{ Results []TMDBResult `json:"results"` }
type Item struct{ Name, PosterURL string }
type Episode struct{ Name, PlayPath string; IsWatched bool }
type Season struct{ Name string; Episodes []Episode }
type ShowDetail struct{ Name, Overview, PosterURL string; Seasons []Season }
type MovieDetail struct{ Name, Overview, PosterURL, PlayPath string; IsWatched bool }
type PageData struct {
	Shows, Movies []Item
	MoviesEnabled bool
	User *User
	AllUsers []User
	Error, Success, PlayPath, MediaPrefix, Language, TMDBKey string
	VLCURL template.URL
	StreamURL string
	ShowDetail *ShowDetail
	MovieDetail *MovieDetail
}

func (d PageData) T(k string) string { return Translate(d.Language, k) }

func loadEnv() {
	f, err := os.Open(".env"); if err != nil { return }; defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		l := strings.TrimSpace(s.Text())
		if l == "" || strings.HasPrefix(l, "#") { continue }
		p := strings.SplitN(l, "=", 2)
		if len(p) == 2 { os.Setenv(strings.TrimSpace(p[0]), strings.TrimSpace(p[1])) }
	}
}

func env(k, d string) string { if v := os.Getenv(k); v != "" { return v }; return d }

func isVid(n string) bool {
	l := strings.ToLower(n)
	return strings.HasSuffix(l, ".mkv") || strings.HasSuffix(l, ".mp4") || strings.HasSuffix(l, ".avi") || strings.HasSuffix(l, ".m4v")
}

func cleanQ(n string) string { return strings.TrimSpace(regexp.MustCompile(`\s*\([\d\-]+\)`).ReplaceAllString(n, "")) }
func stripHTML(s string) string { return regexp.MustCompile(`<[^>]*>`).ReplaceAllString(s, "") }

func main() {
	loadEnv()
	mediaRoot = env("WALLYFIN_MEDIA_ROOT", "./media")
	moviesRoot = env("WALLYFIN_MOVIES_ROOT", "")
	port = env("WALLYFIN_PORT", "8088")
	dataDir = env("WALLYFIN_DATA_DIR", "data")
	if !strings.HasPrefix(port, ":") { port = ":" + port }
	initDB()

	http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))
	http.Handle("/media/", http.StripPrefix("/media/", http.FileServer(http.Dir(mediaRoot))))
	if moviesRoot != "" {
		http.Handle("/movies-media/", http.StripPrefix("/movies-media/", http.FileServer(http.Dir(moviesRoot))))
	}

	http.HandleFunc("/", handleIndex)
	http.HandleFunc("/login", handleLogin)
	http.HandleFunc("/logout", handleLogout)
	http.HandleFunc("/profile", handleProfile)
	http.HandleFunc("/profile/change-password", handleChangePassword)
	http.HandleFunc("/admin", handleAdmin)
	http.HandleFunc("/admin/settings", handleAdminSettings)
	http.HandleFunc("/show", handleShow)
	http.HandleFunc("/movie", handleMovie)
	http.HandleFunc("/play", handlePlay)

	fmt.Printf("🚀 Wallyfin http://localhost%s\n📁 Shows: %s\n", port, mediaRoot)
	if moviesRoot != "" { fmt.Printf("🎥 Movies: %s\n", moviesRoot) }
	log.Fatal(http.ListenAndServe(port, nil))
}

func initDB() {
	os.MkdirAll(dataDir, 0755)
	var err error
	// Hinzugefügt: busy_timeout und WAL-Modus für SQLite
	dbPath := filepath.Join(dataDir, "wallyfin.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(1) // Verhindert 'database is locked' Fehler bei SQLite

	db.Exec(`CREATE TABLE IF NOT EXISTS users(username TEXT PRIMARY KEY, password_hash TEXT, is_admin BOOLEAN)`)
	db.Exec(`CREATE TABLE IF NOT EXISTS sessions(token TEXT PRIMARY KEY, username TEXT)`)
	db.Exec(`CREATE TABLE IF NOT EXISTS watch_history(username TEXT, episode_path TEXT, PRIMARY KEY(username, episode_path))`)
	db.Exec(`CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT)`)
	setIfMissing("language", "de")
	setIfMissing("tmdb_key", "")
	var c int
	db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&c)
	if c == 0 {
		u, p := env("WALLYFIN_ADMIN_USER", "admin"), env("WALLYFIN_ADMIN_PASSWORD", "admin")
		h, _ := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
		db.Exec(`INSERT INTO users(username,password_hash,is_admin) VALUES(?,?,1)`, u, string(h))
		fmt.Printf("⚠️ Admin %s / %s\n", u, p)
	}
}

func setIfMissing(k, v string) {
	var e string
	if db.QueryRow(`SELECT value FROM settings WHERE key=?`, k).Scan(&e) == sql.ErrNoRows {
		db.Exec(`INSERT INTO settings(key,value) VALUES(?,?)`, k, v)
	}
}

func getSet(k string) string { var v string; db.QueryRow(`SELECT value FROM settings WHERE key=?`, k).Scan(&v); return v }

func setSet(k, v string) {
	db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v)
}

func lang() string { l := getSet("language"); if l != "en" && l != "de" { return "de" }; return l }

func user(r *http.Request) *User {
	c, err := r.Cookie("session_token"); if err != nil { return nil }
	var u User
	if db.QueryRow(`SELECT u.username,u.is_admin FROM users u JOIN sessions s ON u.username=s.username WHERE s.token=?`, c.Value).Scan(&u.Username, &u.IsAdmin) != nil {
		return nil
	}
	return &u
}

func watched(u, p string) bool { var n int; db.QueryRow(`SELECT COUNT(*) FROM watch_history WHERE username=? AND episode_path=?`, u, p).Scan(&n); return n > 0 }

func base(u *User) PageData {
	return PageData{User: u, Language: lang(), TMDBKey: getSet("tmdb_key"), MoviesEnabled: moviesRoot != ""}
}

func dlPoster(url, path string) bool {
	resp, err := http.Get(url)
	if err != nil || resp.StatusCode != 200 { if resp != nil { resp.Body.Close() }; return false }
	defer resp.Body.Close()
	f, err := os.Create(path); if err != nil { return false }
	defer f.Close()
	_, err = io.Copy(f, resp.Body); return err == nil
}

func saveMeta(path string, m Metadata) { b, _ := json.MarshalIndent(m, "", "  "); _ = os.WriteFile(path, b, 0644) }

func scrapeShow(name string) {
	dir := filepath.Join(mediaRoot, name)
	metaP := filepath.Join(dir, "metadata.json")
	posterP := filepath.Join(dir, "poster.jpg")
	l := lang()
	if b, err := os.ReadFile(metaP); err == nil {
		var m Metadata
		if json.Unmarshal(b, &m) == nil {
			if _, e := os.Stat(posterP); e == nil && m.Overview != "" && (m.Language == l || m.Language == "") { return }
		}
	}
	q := cleanQ(name)
	m := Metadata{Language: l, Type: "show"}
	key := strings.TrimSpace(getSet("tmdb_key"))
	if key != "" {
		tl := "en-US"; if l == "de" { tl = "de-DE" }
		u := fmt.Sprintf("https://api.themoviedb.org/3/search/tv?api_key=%s&query=%s&language=%s", key, url.QueryEscape(q), tl)
		if resp, err := http.Get(u); err == nil && resp.StatusCode == 200 {
			var s TMDBSearchResponse; json.NewDecoder(resp.Body).Decode(&s); resp.Body.Close()
			if len(s.Results) > 0 {
				it := s.Results[0]
				m.TMDBID, m.Name, m.Overview = it.ID, it.Name, it.Overview
				if it.PosterPath != "" {
					img := "https://image.tmdb.org/t/p/w500" + it.PosterPath
					if dlPoster(img, posterP) { m.PosterURL = "/media/" + url.PathEscape(name) + "/poster.jpg" } else { m.PosterURL = img }
				}
				saveMeta(metaP, m); return
			}
		}
	}
	u := "https://api.tvmaze.com/singlesearch/shows?q=" + url.QueryEscape(q)
	if resp, err := http.Get(u); err == nil && resp.StatusCode == 200 {
		var sh TVMazeShow; json.NewDecoder(resp.Body).Decode(&sh); resp.Body.Close()
		m.IMDBID, m.Name, m.Overview = sh.Externals.IMDB, sh.Name, stripHTML(sh.Summary)
		if sh.Image.Original != "" {
			if dlPoster(sh.Image.Original, posterP) { m.PosterURL = "/media/" + url.PathEscape(name) + "/poster.jpg" } else { m.PosterURL = sh.Image.Original }
		}
		saveMeta(metaP, m)
	}
}

func scrapeMovie(name string) {
	dir := filepath.Join(moviesRoot, name)
	metaP := filepath.Join(dir, "metadata.json")
	posterP := filepath.Join(dir, "poster.jpg")
	l := lang()
	if b, err := os.ReadFile(metaP); err == nil {
		var m Metadata
		if json.Unmarshal(b, &m) == nil {
			if _, e := os.Stat(posterP); e == nil && m.Overview != "" && (m.Language == l || m.Language == "") { return }
		}
	}
	q := cleanQ(name)
	m := Metadata{Language: l, Type: "movie", Name: q}
	key := strings.TrimSpace(getSet("tmdb_key"))
	if key != "" {
		tl := "en-US"; if l == "de" { tl = "de-DE" }
		u := fmt.Sprintf("https://api.themoviedb.org/3/search/movie?api_key=%s&query=%s&language=%s", key, url.QueryEscape(q), tl)
		if resp, err := http.Get(u); err == nil && resp.StatusCode == 200 {
			var s TMDBSearchResponse; json.NewDecoder(resp.Body).Decode(&s); resp.Body.Close()
			if len(s.Results) > 0 {
				it := s.Results[0]
				title := it.Title; if title == "" { title = it.Name }
				m.TMDBID, m.Name, m.Overview = it.ID, title, it.Overview
				if it.PosterPath != "" {
					img := "https://image.tmdb.org/t/p/w500" + it.PosterPath
					if dlPoster(img, posterP) { m.PosterURL = "/movies-media/" + url.PathEscape(name) + "/poster.jpg" } else { m.PosterURL = img }
				}
			}
		}
	}
	saveMeta(metaP, m)
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	u := user(r); if u == nil { http.Redirect(w, r, "/login", http.StatusSeeOther); return }
	d := base(u)
	if ents, err := os.ReadDir(mediaRoot); err == nil {
		for _, e := range ents {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				n := e.Name(); scrapeShow(n)
				p := ""; if _, err := os.Stat(filepath.Join(mediaRoot, n, "poster.jpg")); err == nil { p = "/media/" + url.PathEscape(n) + "/poster.jpg" }
				d.Shows = append(d.Shows, Item{Name: n, PosterURL: p})
			}
		}
	}
	if moviesRoot != "" {
		if ents, err := os.ReadDir(moviesRoot); err == nil {
			for _, e := range ents {
				if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
					n := e.Name(); scrapeMovie(n)
					p := ""; if _, err := os.Stat(filepath.Join(moviesRoot, n, "poster.jpg")); err == nil { p = "/movies-media/" + url.PathEscape(n) + "/poster.jpg" }
					d.Movies = append(d.Movies, Item{Name: n, PosterURL: p})
				}
			}
		}
	}
	render(w, "index.html", d)
}

func handleShow(w http.ResponseWriter, r *http.Request) {
	u := user(r); if u == nil { http.Redirect(w, r, "/login", http.StatusSeeOther); return }
	name := r.URL.Query().Get("name")
	if name == "" || strings.Contains(name, "..") { http.Redirect(w, r, "/", http.StatusSeeOther); return }
	scrapeShow(name)
	dir := filepath.Join(mediaRoot, name)
	det := &ShowDetail{Name: name}
	if _, err := os.Stat(filepath.Join(dir, "poster.jpg")); err == nil { det.PosterURL = "/media/" + url.PathEscape(name) + "/poster.jpg" }
	if b, err := os.ReadFile(filepath.Join(dir, "metadata.json")); err == nil {
		var m Metadata
		if json.Unmarshal(b, &m) == nil {
			det.Overview = m.Overview
			if m.Name != "" { det.Name = m.Name }
			if det.PosterURL == "" { det.PosterURL = m.PosterURL }
		}
	}
	ents, _ := os.ReadDir(dir)
	var root []Episode
	for _, e := range ents {
		if !e.IsDir() && isVid(e.Name()) {
			p := name + "/" + e.Name()
			root = append(root, Episode{Name: e.Name(), PlayPath: p, IsWatched: watched(u.Username, p)})
		}
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			s := Season{Name: e.Name()}
			eps, _ := os.ReadDir(filepath.Join(dir, e.Name()))
			for _, ep := range eps {
				if !ep.IsDir() && isVid(ep.Name()) {
					p := name + "/" + e.Name() + "/" + ep.Name()
					s.Episodes = append(s.Episodes, Episode{Name: ep.Name(), PlayPath: p, IsWatched: watched(u.Username, p)})
				}
			}
			if len(s.Episodes) > 0 { det.Seasons = append(det.Seasons, s) }
		}
	}
	if len(root) > 0 { det.Seasons = append([]Season{{Name: "Extra", Episodes: root}}, det.Seasons...) }
	d := base(u); d.ShowDetail = det; render(w, "show.html", d)
}

func handleMovie(w http.ResponseWriter, r *http.Request) {
	u := user(r); if u == nil { http.Redirect(w, r, "/login", http.StatusSeeOther); return }
	if moviesRoot == "" { http.Redirect(w, r, "/", http.StatusSeeOther); return }
	name := r.URL.Query().Get("name")
	if name == "" || strings.Contains(name, "..") { http.Redirect(w, r, "/", http.StatusSeeOther); return }
	scrapeMovie(name)
	dir := filepath.Join(moviesRoot, name)
	det := &MovieDetail{Name: name}
	if _, err := os.Stat(filepath.Join(dir, "poster.jpg")); err == nil {
		det.PosterURL = "/movies-media/" + url.PathEscape(name) + "/poster.jpg"
	}
	if b, err := os.ReadFile(filepath.Join(dir, "metadata.json")); err == nil {
		var m Metadata
		if json.Unmarshal(b, &m) == nil {
			det.Overview = m.Overview
			if m.Name != "" { det.Name = m.Name }
			if det.PosterURL == "" { det.PosterURL = m.PosterURL }
		}
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if !e.IsDir() && isVid(e.Name()) {
			p := name + "/" + e.Name()
		det.PlayPath = p
			det.IsWatched = watched(u.Username, "movie:"+p)
			break
		}
	}
	d := base(u); d.MovieDetail = det; render(w, "movie.html", d)
}

func handlePlay(w http.ResponseWriter, r *http.Request) {
	u := user(r); if u == nil { http.Redirect(w, r, "/login", http.StatusSeeOther); return }
	file := r.URL.Query().Get("file")
	typ := r.URL.Query().Get("type")
	key := file
	prefix := "/media/"
	if typ == "movie" {
		key = "movie:" + file
		prefix = "/movies-media/"
	}
	if file != "" { 
		db.Exec(`INSERT OR IGNORE INTO watch_history(username,episode_path) VALUES(?,?)`, u.Username, key) 
	}
	d := base(u)
	d.PlayPath = file
	d.MediaPrefix = prefix

	// --- Echte, saubere Stream-URL generieren (mit maskierten Leerzeichen) ---
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	escapedPath := (&url.URL{Path: prefix + file}).EscapedPath()
	d.StreamURL = fmt.Sprintf("%s://%s%s", scheme, r.Host, escapedPath)
	// -------------------------------------------------------------------------

	render(w, "play.html", d)
} 

func handleProfile(w http.ResponseWriter, r *http.Request) {
	u := user(r); if u == nil { http.Redirect(w, r, "/login", http.StatusSeeOther); return }
	render(w, "profile.html", base(u))
}

func handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u := user(r)
	if u == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	d := base(u)
	if r.Method != "POST" {
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	oldP := r.FormValue("old_password")
	newP := r.FormValue("new_password")
	conf := r.FormValue("confirm_password")

	if len(newP) < 4 {
		d.Error = d.T("profile.password_short")
		render(w, "profile.html", d)
		return
	}
	if newP != conf {
		d.Error = d.T("profile.password_mismatch")
		render(w, "profile.html", d)
		return
	}

	var hash string
	err := db.QueryRow(`SELECT password_hash FROM users WHERE username=?`, u.Username).Scan(&hash)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(oldP)) != nil {
		d.Error = d.T("profile.password_wrong")
		render(w, "profile.html", d)
		return
	}

	nh, err := bcrypt.GenerateFromPassword([]byte(newP), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("Error generating hash: %v\n", err)
		d.Error = "Fehler beim Erstellen des Passwort-Hashes."
		render(w, "profile.html", d)
		return
	}

	res, err := db.Exec(`UPDATE users SET password_hash=? WHERE username=?`, string(nh), u.Username)
	if err != nil {
		log.Printf("DB Error updating password for %s: %v\n", u.Username, err)
		d.Error = "Datenbankfehler: Passwort konnte nicht gespeichert werden."
		render(w, "profile.html", d)
		return
	}

	rows, _ := res.RowsAffected()
	if rows == 0 {
		log.Printf("Warning: No rows updated for user %s\n", u.Username)
		d.Error = "Benutzer nicht gefunden oder keine Änderung vorgenommen."
		render(w, "profile.html", d)
		return
	}

	d.Success = d.T("profile.password_changed")
	render(w, "profile.html", d)
}

func handleAdmin(w http.ResponseWriter, r *http.Request) {
	u := user(r); if u == nil || !u.IsAdmin { http.Redirect(w, r, "/", http.StatusSeeOther); return }
	d := base(u)
	if r.Method == "POST" {
		h, _ := bcrypt.GenerateFromPassword([]byte(r.FormValue("password")), bcrypt.DefaultCost)
		if _, err := db.Exec(`INSERT INTO users(username,password_hash,is_admin) VALUES(?,?,0)`, r.FormValue("username"), string(h)); err != nil {
			d.Error = d.T("admin.user_exists")
		}
	}
	rows, _ := db.Query(`SELECT username,is_admin FROM users`); defer rows.Close()
	for rows.Next() { var x User; rows.Scan(&x.Username, &x.IsAdmin); d.AllUsers = append(d.AllUsers, x) }
	render(w, "admin.html", d)
}

func handleAdminSettings(w http.ResponseWriter, r *http.Request) {
	u := user(r); if u == nil || !u.IsAdmin { http.Redirect(w, r, "/", http.StatusSeeOther); return }
	if r.Method == "POST" {
		l := r.FormValue("language"); if l != "de" && l != "en" { l = "de" }
		setSet("language", l); setSet("tmdb_key", strings.TrimSpace(r.FormValue("tmdb_key")))
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	d := base(nil)
	if r.Method == "POST" {
		un, pw := r.FormValue("username"), r.FormValue("password")
		var hash string
		err := db.QueryRow(`SELECT password_hash FROM users WHERE username=?`, un).Scan(&hash)
		if err == nil && bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil {
			b := make([]byte, 32); rand.Read(b); tok := hex.EncodeToString(b)
			db.Exec(`INSERT INTO sessions(token,username) VALUES(?,?)`, tok, un)
			http.SetCookie(w, &http.Cookie{Name: "session_token", Value: tok, Path: "/"})
			http.Redirect(w, r, "/", http.StatusSeeOther); return
		}
		d.Error = d.T("login.error")
	}
	render(w, "login.html", d)
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("session_token"); err == nil {
		db.Exec(`DELETE FROM sessions WHERE token=?`, c.Value)
		http.SetCookie(w, &http.Cookie{Name: "session_token", Value: "", MaxAge: -1, Path: "/"})
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func render(w http.ResponseWriter, name string, d PageData) {
	t, err := template.ParseFiles("templates/layout.html", "templates/"+name)
	if err != nil { http.Error(w, err.Error(), 500); return }
	if err := t.ExecuteTemplate(w, "layout.html", d); err != nil { http.Error(w, err.Error(), 500) }
}
