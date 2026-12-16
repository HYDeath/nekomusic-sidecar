package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/guohuiyuan/music-lib/bilibili"
	"github.com/guohuiyuan/music-lib/fivesing"
	"github.com/guohuiyuan/music-lib/jamendo"
	"github.com/guohuiyuan/music-lib/joox"
	"github.com/guohuiyuan/music-lib/kugou"
	"github.com/guohuiyuan/music-lib/kuwo"
	"github.com/guohuiyuan/music-lib/migu"
	"github.com/guohuiyuan/music-lib/model"
	"github.com/guohuiyuan/music-lib/netease"
	"github.com/guohuiyuan/music-lib/qianqian"
	"github.com/guohuiyuan/music-lib/qq"
	"github.com/guohuiyuan/music-lib/soda"
)

type envelope struct {
	OK       bool             `json:"ok"`
	Error    string           `json:"error,omitempty"`
	Songs    []model.Song     `json:"songs,omitempty"`
	Lists    []model.Playlist `json:"playlists,omitempty"`
	URL      string           `json:"url,omitempty"`
	Lyric    string           `json:"lyric,omitempty"`
	Tlyric   string           `json:"tlyric,omitempty"`
	Trial    bool             `json:"trial,omitempty"`
	VIP      bool             `json:"vip,omitempty"`
	Name     string           `json:"name,omitempty"`
	Cover    string           `json:"cover,omitempty"`
	Artist   string           `json:"artist,omitempty"`
	Album    string           `json:"album,omitempty"`
	Duration int              `json:"duration,omitempty"`
	QR       any              `json:"qr,omitempty"`
	Status   string           `json:"status,omitempty"`
	Cookie   string           `json:"cookie,omitempty"`
	Message  string           `json:"message,omitempty"`
	Total    int              `json:"total,omitempty"`
	Level    string           `json:"level,omitempty"`
	Avatar   string           `json:"avatar,omitempty"`
}

func main() {
	token := strings.TrimSpace(os.Getenv("NEKOMUSIC_TOKEN"))
	launchedByPlugin := token != ""
	if token == "" {
		token = "dev-token"
		log.Println("NEKOMUSIC_TOKEN empty; using dev-token (local only)")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, envelope{OK: true})
	})
	mux.HandleFunc("/search", withAuth(token, handleSearch))
	mux.HandleFunc("/url", withAuth(token, handleURL))
	mux.HandleFunc("/song", withAuth(token, handleSong))
	mux.HandleFunc("/lyric", withAuth(token, handleLyric))
	mux.HandleFunc("/playlist/detail", withAuth(token, handlePlaylistDetail))
	mux.HandleFunc("/album/detail", withAuth(token, handleAlbumDetail))
	mux.HandleFunc("/playlist/recommend", withAuth(token, handleRecommend))
	mux.HandleFunc("/playlist/categories", withAuth(token, handleCategories))
	mux.HandleFunc("/playlist/category", withAuth(token, handleCategoryPlaylists))
	mux.HandleFunc("/playlist/user", withAuth(token, handleUserPlaylists))
	mux.HandleFunc("/playlist/add", withAuth(token, handlePlaylistWrite))
	mux.HandleFunc("/playlist/create", withAuth(token, handlePlaylistWrite))
	mux.HandleFunc("/charts", withAuth(token, handleCharts))
	mux.HandleFunc("/qr/", withAuth(token, handleQR))
	mux.HandleFunc("/account", withAuth(token, handleAccount))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	// 2026-12-10 S20: bounded reads so a stuck local client cannot hold connections forever.
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		if err := srv.Serve(ln); err != nil {
			log.Fatal(err)
		}
	}()
	fmt.Printf("NEKOMUSIC_READY port=%d\n", port)
	_ = os.Stdout.Sync()
	if launchedByPlugin {
		exitWhenParentGone()
	}
	select {}
}

// exitWhenParentGone ends the sidecar once the plugin's stdin pipe closes, so a
// killed or crashed server never leaves an orphan holding the exe locked.
func exitWhenParentGone() {
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}()
}

func withAuth(token string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 2026-12-10 S20: header only (the plugin never used the ?token= fallback), constant-time compare.
		got := strings.TrimSpace(r.Header.Get("X-Neko-Token"))
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			writeJSON(w, 401, envelope{OK: false, Error: "unauthorized"})
			return
		}
		next(w, r)
	}
}

func cookieOf(r *http.Request) string {
	return strings.TrimSpace(r.Header.Get("X-Music-Cookie"))
}

func sourceOf(r *http.Request) string {
	s := normSource(r.URL.Query().Get("source"))
	if s == "qq_wx" {
		return "qq"
	}
	return s
}

func qrSourceOf(raw string) string {
	return normSource(raw)
}

func normSource(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "5sing", "five_sing":
		return "fivesing"
	case "bili":
		return "bilibili"
	default:
		return s
	}
}

func handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		q = strings.TrimSpace(r.URL.Query().Get("keyword"))
	}
	if q == "" {
		writeJSON(w, 400, envelope{OK: false, Error: "missing q"})
		return
	}
	src := sourceOf(r)
	if src == "" {
		src = "netease"
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	c := cookieOf(r)
	if kind == "playlist" || kind == "album" {
		fn := playlistSearchPagedFunc(src, c, page, limit, kind == "album")
		if fn == nil {
			writeJSON(w, 400, envelope{OK: false, Error: "unsupported source"})
			return
		}
		lists, err := fn(q)
		if err != nil {
			writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
			return
		}
		writeJSON(w, 200, envelope{OK: true, Lists: lists})
		return
	}
	result, err := searchPaged(src, c, q, page, limit)
	if err != nil {
		writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, 200, envelope{OK: true, Songs: result.Songs, Total: result.Total})
}

func handleURL(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	cookie := cookieOf(r)
	song := resolveSong(src, cookie, id, r)
	if quality := normQuality(r.URL.Query().Get("quality")); quality != "" {
		u, level, trial, err := qualityURL(src, cookie, id, song, quality)
		if err != errUnsupportedQuality {
			if err != nil {
				writeJSON(w, 502, envelope{OK: false, Error: err.Error(), VIP: song.IsVIP, Trial: true})
				return
			}
			if strings.TrimSpace(u) == "" || trial {
				writeJSON(w, 200, envelope{OK: true, URL: u, Trial: true, VIP: song.IsVIP})
				return
			}
			writeJSON(w, 200, envelope{OK: true, URL: u, Level: level, VIP: song.IsVIP, Name: song.Name,
				Artist: song.Artist, Album: song.Album, Cover: song.Cover, Duration: song.Duration})
			return
		}
	}
	fn := downloadFunc(src, cookie)
	if fn == nil {
		writeJSON(w, 400, envelope{OK: false, Error: "unsupported source"})
		return
	}
	url, err := fn(song)
	if err != nil {
		writeJSON(w, 502, envelope{OK: false, Error: err.Error(), VIP: song.IsVIP, Trial: true})
		return
	}
	if strings.TrimSpace(url) == "" {
		writeJSON(w, 200, envelope{OK: true, Trial: true, VIP: song.IsVIP})
		return
	}
	writeJSON(w, 200, envelope{
		OK:       true,
		URL:      url,
		VIP:      song.IsVIP,
		Name:     song.Name,
		Artist:   song.Artist,
		Album:    song.Album,
		Cover:    song.Cover,
		Duration: song.Duration,
	})
}

func handleSong(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if src == "" || id == "" {
		writeJSON(w, 400, envelope{OK: false, Error: "missing source/id"})
		return
	}
	song, err := parseSong(src, cookieOf(r), id)
	if err != nil || song == nil {
		writeJSON(w, 200, envelope{OK: true, Name: "", Duration: 0})
		return
	}
	writeJSON(w, 200, envelope{
		OK:       true,
		Name:     song.Name,
		Artist:   song.Artist,
		Album:    song.Album,
		Cover:    song.Cover,
		Duration: song.Duration,
		VIP:      song.IsVIP,
	})
}

func handleLyric(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	cookie := cookieOf(r)
	song := resolveSong(src, cookie, id, r)
	fn := lyricFunc(src, cookie)
	if fn == nil {
		writeJSON(w, 400, envelope{OK: false, Error: "unsupported source"})
		return
	}
	lyric, err := fn(song)
	if err != nil {
		writeJSON(w, 200, envelope{OK: true, Lyric: "", Tlyric: ""})
		return
	}
	orig, trans := splitLyricPair(lyric)
	writeJSON(w, 200, envelope{OK: true, Lyric: orig, Tlyric: trans})
}

func handlePlaylistDetail(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if src == "" || id == "" {
		writeJSON(w, 400, envelope{OK: false, Error: "missing source/id"})
		return
	}
	fn := playlistDetailFunc(src, cookieOf(r))
	if fn == nil {
		writeJSON(w, 400, envelope{OK: false, Error: "unsupported source"})
		return
	}
	songs, err := fn(id)
	if err != nil {
		writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
		return
	}
	name := id
	cover := ""
	if parse := playlistParseFunc(src, cookieOf(r)); parse != nil {
		if pl, more, pErr := parse(id); pErr == nil && pl != nil {
			if pl.Name != "" {
				name = pl.Name
			}
			cover = pl.Cover
			if len(more) > 0 && len(songs) == 0 {
				songs = more
			}
		}
	}
	writeJSON(w, 200, envelope{OK: true, Name: name, Cover: cover, Songs: songs})
}

func handleAlbumDetail(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	id = strings.TrimPrefix(id, "album:")
	if src == "" || id == "" {
		writeJSON(w, 400, envelope{OK: false, Error: "missing source/id"})
		return
	}
	cookie := cookieOf(r)
	name := id
	cover := ""
	var songs []model.Song
	if parse := albumParseFunc(src, cookie); parse != nil {
		if pl, more, pErr := parse(id); pErr == nil {
			if pl != nil {
				if pl.Name != "" {
					name = pl.Name
				}
				cover = pl.Cover
			}
			songs = more
		}
	}
	if len(songs) == 0 {
		fn := albumDetailFunc(src, cookie)
		if fn == nil {
			writeJSON(w, 400, envelope{OK: false, Error: "unsupported source"})
			return
		}
		more, err := fn(id)
		if err != nil {
			writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
			return
		}
		songs = more
	}
	writeJSON(w, 200, envelope{OK: true, Name: name, Cover: cover, Songs: songs})
}

func handleRecommend(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	if src == "" {
		src = "netease"
	}
	cookie := cookieOf(r)
	if cached, ok := recommendCacheGet(src, cookie); ok {
		writeJSON(w, 200, envelope{OK: true, Lists: cached})
		return
	}
	var lists []model.Playlist
	var err error
	if fn := recommendFunc(src, cookie); fn != nil {
		lists, err = fn()
	} else if search := playlistSearchFunc(src, cookie); search != nil {
		lists, err = searchRecommendPlaylists(src, search)
	} else {
		writeJSON(w, 200, envelope{OK: true, Lists: []model.Playlist{}})
		return
	}
	if err != nil {
		writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
		return
	}
	fillPlaylistCovers(src, cookie, lists, recommendCoverLimit(src))
	recommendCachePut(src, cookie, lists)
	writeJSON(w, 200, envelope{OK: true, Lists: lists})
}

func handleCategories(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	if src == "" {
		src = "netease"
	}
	fn := categoryListFunc(src, cookieOf(r))
	if fn == nil {
		writeJSON(w, 200, envelope{OK: true, Lists: []model.Playlist{}})
		return
	}
	cats, err := fn()
	if err != nil {
		writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, 200, envelope{OK: true, Lists: categoriesAsPlaylists(cats)})
}

func handleCategoryPlaylists(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	if src == "" {
		src = "netease"
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		id = strings.TrimSpace(r.URL.Query().Get("category_id"))
	}
	if id == "" {
		id = strings.TrimSpace(r.URL.Query().Get("cat"))
	}
	id = normalizeCategoryID(id)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 24
	}
	cookie := cookieOf(r)
	fn := categoryPlaylistsFunc(src, cookie)
	if fn == nil {
		writeJSON(w, 200, envelope{OK: true, Lists: []model.Playlist{}})
		return
	}
	lists, err := fn(id, page, limit)
	if err != nil {
		writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
		return
	}
	fillPlaylistCovers(src, cookie, lists, 24)
	writeJSON(w, 200, envelope{OK: true, Lists: lists})
}

func normalizeCategoryID(id string) string {
	id = strings.TrimSpace(id)
	switch strings.ToLower(id) {
	case "", "all", "__all__", "全部":
		return ""
	default:
		return id
	}
}

func categoriesAsPlaylists(cats []model.PlaylistCategory) []model.Playlist {
	var all, hot, rest []model.PlaylistCategory
	for _, c := range cats {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		id := strings.TrimSpace(c.ID)
		if id == "" {
			id = "__all__"
		}
		c.ID = id
		c.Name = name
		if id == "__all__" || name == "全部" {
			all = append(all, c)
		} else if c.Hot {
			hot = append(hot, c)
		} else {
			rest = append(rest, c)
		}
	}
	picked := append(append(all, hot...), rest...)
	if len(picked) > 24 {
		picked = picked[:24]
	}
	out := make([]model.Playlist, 0, len(picked))
	for _, c := range picked {
		out = append(out, model.Playlist{
			Source:     c.Source,
			ID:         c.ID,
			Name:       c.Name,
			Creator:    c.Group,
			TrackCount: c.Count,
		})
	}
	return out
}

func recommendKeyword(src string) string {
	switch src {
	case "jamendo":
		return "popular"
	case "joox":
		return "熱門"
	default:
		return "热门"
	}
}

func recommendKeywords(src string) []string {
	if src == "bilibili" {
		return []string{"热门", "音乐", "官方"}
	}
	return []string{recommendKeyword(src)}
}

func searchRecommendPlaylists(src string, search func(string) ([]model.Playlist, error)) ([]model.Playlist, error) {
	var lastErr error
	for _, kw := range recommendKeywords(src) {
		lists, err := search(kw)
		if err != nil {
			lastErr = err
			continue
		}
		if len(lists) > 0 {
			return lists, nil
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return []model.Playlist{}, nil
}

func recommendCoverLimit(src string) int {
	if src == "bilibili" {
		return 0
	}
	return 24
}

type recommendCacheEntry struct {
	lists []model.Playlist
	exp   time.Time
}

var (
	recommendCacheMu sync.Mutex
	recommendCache   = map[string]recommendCacheEntry{}
)

const recommendCacheTTL = 45 * time.Second

func recommendCacheKey(src, cookie string) string {
	if len(cookie) > 24 {
		cookie = cookie[:24]
	}
	return src + "|" + strconv.Itoa(len(cookie)) + "|" + cookie
}

func recommendCacheGet(src, cookie string) ([]model.Playlist, bool) {
	key := recommendCacheKey(src, cookie)
	recommendCacheMu.Lock()
	defer recommendCacheMu.Unlock()
	ent, ok := recommendCache[key]
	if !ok || time.Now().After(ent.exp) || len(ent.lists) == 0 {
		return nil, false
	}
	out := make([]model.Playlist, len(ent.lists))
	copy(out, ent.lists)
	return out, true
}

func recommendCachePut(src, cookie string, lists []model.Playlist) {
	if len(lists) == 0 {
		return
	}
	key := recommendCacheKey(src, cookie)
	stored := make([]model.Playlist, len(lists))
	copy(stored, lists)
	recommendCacheMu.Lock()
	recommendCache[key] = recommendCacheEntry{lists: stored, exp: time.Now().Add(recommendCacheTTL)}
	recommendCacheMu.Unlock()
}

func fillPlaylistCovers(src, cookie string, lists []model.Playlist, limit int) {
	parse := playlistParseFunc(src, cookie)
	if parse == nil || limit <= 0 {
		return
	}
	var wg sync.WaitGroup
	for i := range lists {
		if strings.TrimSpace(lists[i].Cover) != "" {
			continue
		}
		if limit <= 0 {
			break
		}
		limit--
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			pl, songs, err := parse(lists[i].ID)
			if err != nil {
				return
			}
			cover := ""
			if pl != nil {
				cover = strings.TrimSpace(pl.Cover)
			}
			if cover == "" && len(songs) > 0 {
				cover = strings.TrimSpace(songs[0].Cover)
			}
			if cover != "" {
				lists[i].Cover = cover
			}
		}()
	}
	wg.Wait()
}

func handlePlaylistWrite(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, envelope{OK: false, Error: "use plugin weapi write"})
}

func handleUserPlaylists(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 30
	}
	fn := userPlaylistFunc(src, cookieOf(r))
	if fn == nil {
		writeJSON(w, 200, envelope{OK: true, Lists: []model.Playlist{}})
		return
	}
	lists, err := fn(page, limit)
	if err != nil {
		writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, 200, envelope{OK: true, Lists: lists})
}

func handleCharts(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	if src == "" || src == "all" {
		src = "netease"
	}
	if src != "netease" {
		writeJSON(w, 200, envelope{OK: true, Lists: []model.Playlist{}})
		return
	}
	writeJSON(w, 200, envelope{OK: true, Lists: officialNeteaseCharts()})
}

func officialNeteaseCharts() []model.Playlist {
	return []model.Playlist{
		{ID: "19723756", Name: "飙升榜", Source: "netease", Creator: "官方榜", Cover: officialChartCover("19723756")},
		{ID: "3779629", Name: "新歌榜", Source: "netease", Creator: "官方榜", Cover: officialChartCover("3779629")},
		{ID: "3778678", Name: "热歌榜", Source: "netease", Creator: "官方榜", Cover: officialChartCover("3778678")},
	}
}

func officialChartCover(id string) string {
	switch id {
	case "19723756":
		return "https://p1.music.126.net/DrRIg6CrgDfVLEph9SNh7w==/18696095720518497.jpg"
	case "3779629":
		return "https://p1.music.126.net/N2HO5xfYEqyQ8q6oxCw8IQ==/18713687900168090.jpg"
	case "3778678":
		return "https://p2.music.126.net/2zSNIqTcpHL2jIvU6hG0EA==/109951163843911584.jpg"
	default:
		return ""
	}
}

func handleQR(w http.ResponseWriter, r *http.Request) {
	source := qrSourceOf(strings.Trim(strings.TrimPrefix(r.URL.Path, "/qr/"), "/"))
	if source == "" {
		writeJSON(w, 400, envelope{OK: false, Error: "missing source"})
		return
	}
	if r.Method == http.MethodPost {
		fn := qrCreateFunc(source)
		if fn == nil {
			writeJSON(w, 404, envelope{OK: false, Error: "unsupported qr source"})
			return
		}
		session, err := fn()
		if err != nil {
			writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
			return
		}
		writeJSON(w, 200, envelope{OK: true, QR: session})
		return
	}
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		writeJSON(w, 400, envelope{OK: false, Error: "missing key"})
		return
	}
	fn := qrCheckFunc(source)
	if fn == nil {
		writeJSON(w, 404, envelope{OK: false, Error: "unsupported qr source"})
		return
	}
	result, err := fn(key)
	if err != nil {
		writeJSON(w, 502, envelope{OK: false, Error: err.Error()})
		return
	}
	cookie := ""
	status := ""
	message := ""
	if result != nil {
		status = string(result.Status)
		message = result.Message
		cookie = strings.TrimSpace(result.Cookie)
		if cookie == "" && len(result.Cookies) > 0 {
			parts := make([]string, 0, len(result.Cookies))
			for k, v := range result.Cookies {
				if strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" {
					continue
				}
				parts = append(parts, k+"="+v)
			}
			cookie = strings.Join(parts, "; ")
		}
	}
	writeJSON(w, 200, envelope{OK: true, Status: status, Cookie: cookie, Message: message, QR: result})
}

func songFromQuery(r *http.Request) model.Song {
	src := sourceOf(r)
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	song := model.Song{ID: id, Source: src}
	if extra := strings.TrimSpace(r.URL.Query().Get("extra")); extra != "" {
		var m map[string]string
		if json.Unmarshal([]byte(extra), &m) == nil {
			song.Extra = m
		}
	}
	return song
}

func resolveSong(source, cookie, id string, r *http.Request) *model.Song {
	fallback := songFromQuery(r)
	if source == "" {
		source = fallback.Source
	}
	if id == "" {
		id = fallback.ID
	}
	// Only Bilibili needs Parse() before GetDownloadURL (bvid/cid in Extra).
	// Other sources already resolve from raw id and must not pay an extra network hop.
	if source != "bilibili" {
		return &fallback
	}
	parsed, err := parseSong(source, cookie, id)
	if err != nil || parsed == nil {
		return &fallback
	}
	if parsed.Source == "" {
		parsed.Source = source
	}
	if strings.TrimSpace(parsed.ID) == "" {
		parsed.ID = id
	}
	if len(fallback.Extra) > 0 {
		if parsed.Extra == nil {
			parsed.Extra = map[string]string{}
		}
		for k, v := range fallback.Extra {
			if _, ok := parsed.Extra[k]; !ok {
				parsed.Extra[k] = v
			}
		}
	}
	return parsed
}

func parseSong(source, cookie, id string) (*model.Song, error) {
	switch source {
	case "netease":
		return netease.New(cookie).Parse("https://music.163.com/#/song?id=" + id)
	case "qq":
		return qq.New(cookie).Parse("https://y.qq.com/n/ryqq/songDetail/" + id)
	case "kugou":
		if song, err := kugou.New(cookie).Parse(id); err == nil && song != nil {
			return song, nil
		}
		return &model.Song{ID: id, Source: source, Name: id}, nil
	case "kuwo":
		return kuwo.New(cookie).Parse("http://www.kuwo.cn/play_detail/" + id)
	case "migu":
		return migu.New(cookie).Parse(id)
	case "qianqian":
		return qianqian.New(cookie).Parse(id)
	case "soda":
		return soda.New(cookie).Parse(id)
	case "fivesing":
		return fivesing.New(cookie).Parse(id)
	case "jamendo":
		return jamendo.New(cookie).Parse(id)
	case "joox":
		return joox.New(cookie).Parse(id)
	case "bilibili":
		return parseBilibiliSong(cookie, id)
	default:
		return &model.Song{ID: id, Source: source}, nil
	}
}

func parseBilibiliSong(cookie, id string) (*model.Song, error) {
	bv, au := splitBiliID(id)
	cli := bilibili.New(cookie)
	if bv != "" {
		if song, err := cli.Parse("https://www.bilibili.com/video/" + bv); err == nil && usableBiliSong(song) {
			return keepBiliSong(song, id), nil
		}
		if song, err := cli.Parse(bv); err == nil && usableBiliSong(song) {
			return keepBiliSong(song, id), nil
		}
	}
	if au != "" {
		if song, err := cli.Parse("https://www.bilibili.com/audio/au" + au); err == nil && usableBiliSong(song) {
			return keepBiliSong(song, id), nil
		}
	}
	if song, err := cli.Parse(id); err == nil && usableBiliSong(song) {
		return keepBiliSong(song, id), nil
	}
	return &model.Song{ID: id, Source: "bilibili"}, nil
}

func usableBiliSong(song *model.Song) bool {
	if song == nil {
		return false
	}
	return strings.TrimSpace(song.Name) != "" || strings.TrimSpace(song.Cover) != "" || song.Duration > 0
}

func keepBiliSong(song *model.Song, id string) *model.Song {
	song.Source = "bilibili"
	if strings.TrimSpace(song.ID) == "" {
		song.ID = id
	}
	return song
}

func splitBiliID(id string) (bv, au string) {
	id = strings.TrimSpace(id)
	if i := strings.Index(id, "|"); i >= 0 {
		left, right := strings.TrimSpace(id[:i]), strings.TrimSpace(id[i+1:])
		if isBVID(left) {
			bv = left
		} else if isBVID(right) {
			bv = right
		}
		if au == "" {
			au = digitsOnly(left)
		}
		if !isBVID(right) {
			if d := digitsOnly(right); d != "" {
				au = d
			}
		}
		return
	}
	if isBVID(id) {
		return id, ""
	}
	return "", digitsOnly(id)
}

func isBVID(s string) bool {
	u := strings.ToUpper(s)
	return strings.HasPrefix(u, "BV") && len(u) >= 8
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func searchFunc(source, cookie string) func(string) ([]model.Song, error) {
	return searchPagedFunc(source, cookie, 1, 50)
}

func searchPagedFunc(source, cookie string, page, limit int) func(string) ([]model.Song, error) {
	switch source {
	case "netease":
		return netease.New(cookie).Search
	case "qq":
		return func(q string) ([]model.Song, error) { return searchQQSongs(cookie, q, page, limit) }
	case "kugou":
		return kugou.New(cookie).Search
	case "kuwo":
		return kuwo.New(cookie).Search
	case "migu":
		return migu.New(cookie).Search
	case "qianqian":
		return qianqian.New(cookie).Search
	case "fivesing":
		return fivesing.New(cookie).Search
	case "jamendo":
		return jamendo.New(cookie).Search
	case "joox":
		return joox.New(cookie).Search
	case "bilibili":
		return bilibili.New(cookie).Search
	default:
		return nil
	}
}

func playlistSearchPagedFunc(source, cookie string, page, limit int, album bool) func(string) ([]model.Playlist, error) {
	if album {
		if source == "qq" {
			return func(q string) ([]model.Playlist, error) { return searchQQAlbums(cookie, q, page, limit) }
		}
		return albumSearchFunc(source, cookie)
	}
	if source == "qq" {
		return func(q string) ([]model.Playlist, error) { return searchQQPlaylists(cookie, q, page, limit) }
	}
	return playlistSearchFunc(source, cookie)
}

func playlistSearchFunc(source, cookie string) func(string) ([]model.Playlist, error) {
	switch source {
	case "netease":
		return netease.New(cookie).SearchPlaylist
	case "qq":
		return func(q string) ([]model.Playlist, error) { return searchQQPlaylists(cookie, q, 1, 50) }
	case "kugou":
		return kugou.New(cookie).SearchPlaylist
	case "kuwo":
		return kuwo.New(cookie).SearchPlaylist
	case "migu":
		return migu.New(cookie).SearchPlaylist
	case "qianqian":
		return qianqian.New(cookie).SearchPlaylist
	case "soda":
		return soda.New(cookie).SearchPlaylist
	case "fivesing":
		return fivesing.New(cookie).SearchPlaylist
	case "jamendo":
		return jamendo.New(cookie).SearchPlaylist
	case "joox":
		return joox.New(cookie).SearchPlaylist
	case "bilibili":
		return bilibili.New(cookie).SearchPlaylist
	default:
		return nil
	}
}

func albumSearchFunc(source, cookie string) func(string) ([]model.Playlist, error) {
	switch source {
	case "netease":
		return netease.New(cookie).SearchAlbum
	case "qq":
		return func(q string) ([]model.Playlist, error) { return searchQQAlbums(cookie, q, 1, 50) }
	case "kugou":
		return kugou.New(cookie).SearchAlbum
	case "kuwo":
		return kuwo.New(cookie).SearchAlbum
	case "migu":
		return migu.New(cookie).SearchAlbum
	case "qianqian":
		return qianqian.New(cookie).SearchAlbum
	case "soda":
		return soda.New(cookie).SearchAlbum
	case "jamendo":
		return jamendo.New(cookie).SearchAlbum
	case "joox":
		return joox.New(cookie).SearchAlbum
	default:
		return nil
	}
}

func albumDetailFunc(source, cookie string) func(string) ([]model.Song, error) {
	switch source {
	case "netease":
		return netease.New(cookie).GetAlbumSongs
	case "qq":
		return qq.New(cookie).GetAlbumSongs
	case "kugou":
		return kugou.New(cookie).GetAlbumSongs
	case "kuwo":
		return kuwo.New(cookie).GetAlbumSongs
	case "migu":
		return migu.New(cookie).GetAlbumSongs
	case "qianqian":
		return qianqian.New(cookie).GetAlbumSongs
	case "soda":
		return soda.New(cookie).GetAlbumSongs
	case "jamendo":
		return jamendo.New(cookie).GetAlbumSongs
	case "joox":
		return joox.New(cookie).GetAlbumSongs
	default:
		return nil
	}
}

func albumParseFunc(source, cookie string) func(string) (*model.Playlist, []model.Song, error) {
	switch source {
	case "netease":
		return netease.New(cookie).ParseAlbum
	case "qq":
		return qq.New(cookie).ParseAlbum
	case "kugou":
		return kugou.New(cookie).ParseAlbum
	case "kuwo":
		return kuwo.New(cookie).ParseAlbum
	case "migu":
		return migu.New(cookie).ParseAlbum
	case "qianqian":
		return qianqian.New(cookie).ParseAlbum
	case "soda":
		return soda.New(cookie).ParseAlbum
	case "jamendo":
		return jamendo.New(cookie).ParseAlbum
	case "joox":
		return joox.New(cookie).ParseAlbum
	default:
		return nil
	}
}

func downloadFunc(source, cookie string) func(*model.Song) (string, error) {
	switch source {
	case "netease":
		return netease.New(cookie).GetDownloadURL
	case "qq":
		return func(s *model.Song) (string, error) { return qqPlayURL(cookie, s) }
	case "kugou":
		return kugou.New(cookie).GetDownloadURL
	case "kuwo":
		return kuwo.New(cookie).GetDownloadURL
	case "migu":
		return migu.New(cookie).GetDownloadURL
	case "qianqian":
		return qianqian.New(cookie).GetDownloadURL
	case "soda":
		return soda.New(cookie).GetDownloadURL
	case "fivesing":
		return fivesing.New(cookie).GetDownloadURL
	case "jamendo":
		return jamendo.New(cookie).GetDownloadURL
	case "joox":
		return joox.New(cookie).GetDownloadURL
	case "bilibili":
		return bilibili.New(cookie).GetDownloadURL
	default:
		return nil
	}
}

func lyricFunc(source, cookie string) func(*model.Song) (string, error) {
	switch source {
	case "netease":
		return netease.New(cookie).GetLyrics
	case "qq":
		return qq.New(cookie).GetLyrics
	case "kugou":
		return kugou.New(cookie).GetLyrics
	case "kuwo":
		return kuwo.New(cookie).GetLyrics
	case "migu":
		return migu.New(cookie).GetLyrics
	case "qianqian":
		return qianqian.New(cookie).GetLyrics
	case "soda":
		return soda.New(cookie).GetLyrics
	case "fivesing":
		return fivesing.New(cookie).GetLyrics
	case "jamendo":
		return jamendo.New(cookie).GetLyrics
	case "joox":
		return joox.New(cookie).GetLyrics
	case "bilibili":
		return bilibili.New(cookie).GetLyrics
	default:
		return nil
	}
}

func splitLyricPair(lyric string) (string, string) {
	lyric = strings.TrimSpace(lyric)
	if lyric == "" {
		return "", ""
	}
	parts := strings.Split(lyric, "\n\n")
	if len(parts) >= 2 && looksLikeLrc(parts[0]) && looksLikeLrc(parts[1]) {
		return strings.TrimSpace(parts[0]), strings.TrimSpace(strings.Join(parts[1:], "\n\n"))
	}
	return lyric, ""
}

func looksLikeLrc(text string) bool {
	return strings.Contains(text, "[") && strings.Contains(text, "]")
}

func playlistDetailFunc(source, cookie string) func(string) ([]model.Song, error) {
	switch source {
	case "netease":
		return netease.New(cookie).GetPlaylistSongs
	case "qq":
		return qq.New(cookie).GetPlaylistSongs
	case "kugou":
		return kugou.New(cookie).GetPlaylistSongs
	case "kuwo":
		return kuwo.New(cookie).GetPlaylistSongs
	case "migu":
		return migu.New(cookie).GetPlaylistSongs
	case "qianqian":
		return qianqian.New(cookie).GetPlaylistSongs
	case "soda":
		return soda.New(cookie).GetPlaylistSongs
	case "fivesing":
		return fivesing.New(cookie).GetPlaylistSongs
	case "jamendo":
		return jamendo.New(cookie).GetPlaylistSongs
	case "joox":
		return joox.New(cookie).GetPlaylistSongs
	case "bilibili":
		return bilibili.New(cookie).GetPlaylistSongs
	default:
		return nil
	}
}

func playlistParseFunc(source, cookie string) func(string) (*model.Playlist, []model.Song, error) {
	switch source {
	case "netease":
		return netease.New(cookie).ParsePlaylist
	case "qq":
		return qq.New(cookie).ParsePlaylist
	case "kugou":
		return kugou.New(cookie).ParsePlaylist
	case "kuwo":
		return kuwo.New(cookie).ParsePlaylist
	case "migu":
		return migu.New(cookie).ParsePlaylist
	case "qianqian":
		return qianqian.New(cookie).ParsePlaylist
	case "soda":
		return soda.New(cookie).ParsePlaylist
	case "fivesing":
		return fivesing.New(cookie).ParsePlaylist
	case "jamendo":
		return jamendo.New(cookie).ParsePlaylist
	case "joox":
		return joox.New(cookie).ParsePlaylist
	case "bilibili":
		return bilibili.New(cookie).ParsePlaylist
	default:
		return nil
	}
}

func categoryListFunc(source, cookie string) func() ([]model.PlaylistCategory, error) {
	switch source {
	case "netease":
		return netease.New(cookie).GetPlaylistCategories
	case "qq":
		return qq.New(cookie).GetPlaylistCategories
	case "kugou":
		return kugou.New(cookie).GetPlaylistCategories
	case "kuwo":
		return kuwo.New(cookie).GetPlaylistCategories
	case "migu":
		return migu.New(cookie).GetPlaylistCategories
	case "qianqian":
		return qianqian.New(cookie).GetPlaylistCategories
	case "joox":
		return joox.New(cookie).GetPlaylistCategories
	default:
		return nil
	}
}

func categoryPlaylistsFunc(source, cookie string) func(string, int, int) ([]model.Playlist, error) {
	switch source {
	case "netease":
		return netease.New(cookie).GetCategoryPlaylists
	case "qq":
		return qq.New(cookie).GetCategoryPlaylists
	case "kugou":
		return kugou.New(cookie).GetCategoryPlaylists
	case "kuwo":
		return kuwo.New(cookie).GetCategoryPlaylists
	case "migu":
		return migu.New(cookie).GetCategoryPlaylists
	case "qianqian":
		return qianqian.New(cookie).GetCategoryPlaylists
	case "joox":
		return joox.New(cookie).GetCategoryPlaylists
	default:
		return nil
	}
}

func recommendFunc(source, cookie string) func() ([]model.Playlist, error) {
	switch source {
	case "netease":
		return netease.New(cookie).GetRecommendedPlaylists
	case "qq":
		return qq.New(cookie).GetRecommendedPlaylists
	case "kugou":
		return kugou.New(cookie).GetRecommendedPlaylists
	case "kuwo":
		return kuwo.New(cookie).GetRecommendedPlaylists
	default:
		return nil
	}
}

func userPlaylistFunc(source, cookie string) func(int, int) ([]model.Playlist, error) {
	switch source {
	case "netease":
		return netease.New(cookie).GetUserPlaylists
	case "qq":
		return qq.New(cookie).GetUserPlaylists
	case "kugou":
		return kugou.New(cookie).GetUserPlaylists
	case "soda":
		return soda.New(cookie).GetUserPlaylists
	default:
		return nil
	}
}

// Bilibili has no QR login here: NekoVideo's one Bilibili login is the plugin's own (BilibiliPassport),
// shared by the video and the music pages (2026-12-15 login-dedup).
func qrCreateFunc(source string) func() (*model.QRLoginSession, error) {
	switch source {
	case "netease":
		return netease.CreateQRLogin
	case "qq":
		return qq.CreateQRLogin
	case "qq_wx":
		return qq.CreateWXQRLogin
	case "kugou":
		return kugou.CreateQRLogin
	default:
		return nil
	}
}

func qrCheckFunc(source string) func(string) (*model.QRLoginResult, error) {
	switch source {
	case "netease":
		return netease.CheckQRLogin
	case "qq":
		return qqCheckQRLogin
	case "qq_wx":
		return qq.CheckWXQRLogin
	case "kugou":
		return kugou.CheckQRLogin
	default:
		return nil
	}
}

func writeJSON(w http.ResponseWriter, status int, body envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
