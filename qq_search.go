package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

const (
	qqSearchUA       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/127.0.0.0 Safari/537.36"
	qqSearchReferer  = "https://y.qq.com/n/ryqq/search"
	qqMusicuURL      = "https://u.y.qq.com/cgi-bin/musicu.fcg"
	qqSongSearchURL  = "https://c.y.qq.com/soso/fcgi-bin/client_search_cp"
	qqLegacySearchURL = "http://c.y.qq.com/soso/fcgi-bin/search_for_qq_cp"
	qqSmartboxURLBase = "https://c.y.qq.com/splcloud/fcgi-bin/smartbox_new.fcg"
	qqListSearchURL  = "https://c.y.qq.com/soso/fcgi-bin/client_music_search_songlist"
)

var qqHTTP = &http.Client{Timeout: 10 * time.Second}

func searchQQSongs(cookie, keyword string, page, limit int) ([]model.Song, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, fmt.Errorf("empty keyword")
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 80 {
		limit = 50
	}
	// musicu / new_json client_search_cp often return code=0 with empty lists.
	// search_for_qq_cp and smartbox still return VIP hits (including 周杰伦).
	merged := make([]model.Song, 0, limit)
	seen := map[string]bool{}
	add := func(songs []model.Song) {
		for _, song := range songs {
			if song.ID == "" || seen[song.ID] {
				continue
			}
			seen[song.ID] = true
			merged = append(merged, song)
		}
	}
	if body, err := qqGet(qqLegacySongSearchURL(keyword, page, limit), cookie, "https://y.qq.com/"); err == nil {
		add(songsFromClientSearch(body))
	}
	if page == 1 {
		if body, err := qqGet(qqSmartboxURL(keyword), cookie, "https://y.qq.com/"); err == nil {
			add(songsFromSmartbox(body))
		}
	}
	if len(merged) == 0 {
		add(songsFromMusicu(qqMusicuSearch(cookie, keyword, 0, page, limit)))
	}
	if len(merged) == 0 {
		if body, err := qqGet(qqClientSearchURL(keyword, 0, page, limit), cookie, qqSearchReferer); err == nil {
			add(songsFromClientSearch(body))
		}
	}
	if len(merged) == 0 {
		return nil, fmt.Errorf("qq song search empty")
	}
	return merged, nil
}

func searchQQSongsPaged(cookie, keyword string, page, limit int) (pagedSongs, error) {
	songs, err := searchQQSongs(cookie, keyword, page, limit)
	if err != nil {
		return pagedSongs{}, err
	}
	total := 0
	if body, getErr := qqGet(qqLegacySongSearchURL(keyword, page, limit), cookie, "https://y.qq.com/"); getErr == nil {
		total = qqJSONInt(body, "data", "song", "totalnum")
		if total == 0 {
			total = qqJSONInt(body, "data", "song", "totalNum")
		}
	}
	offset := (page - 1) * limit
	return pagedSongs{Songs: songs, Total: inferSearchTotal(offset, len(songs), limit, total)}, nil
}

func qqJSONInt(body []byte, path ...string) int {
	return jsonInt(jsonWalk(body, path...))
}

func searchQQPlaylists(cookie, keyword string, page, limit int) ([]model.Playlist, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, fmt.Errorf("empty keyword")
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 80 {
		limit = 50
	}
	if lists := playlistsFromMusicu(qqMusicuSearch(cookie, keyword, 3, page, limit)); len(lists) > 0 {
		return lists, nil
	}
	params := url.Values{}
	params.Set("query", keyword)
	params.Set("page_no", strconv.Itoa(page-1))
	params.Set("num_per_page", strconv.Itoa(limit))
	params.Set("format", "json")
	params.Set("inCharset", "utf8")
	params.Set("outCharset", "utf-8")
	params.Set("remoteplace", "txt.yqq.playlist")
	params.Set("flag_qc", "0")
	body, err := qqGet(qqListSearchURL+"?"+params.Encode(), cookie, "https://y.qq.com/portal/search.html")
	if err != nil {
		return nil, err
	}
	lists := playlistsFromClientSearch(body)
	if len(lists) == 0 {
		return nil, fmt.Errorf("qq playlist search empty")
	}
	return lists, nil
}

func searchQQAlbums(cookie, keyword string, page, limit int) ([]model.Playlist, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, fmt.Errorf("empty keyword")
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 80 {
		limit = 50
	}
	if page == 1 {
		if body, err := qqGet(qqSmartboxURL(keyword), cookie, "https://y.qq.com/"); err == nil {
			if lists := albumsFromSmartbox(body); len(lists) > 0 {
				return lists, nil
			}
		}
	}
	if lists := albumsFromMusicu(qqMusicuSearch(cookie, keyword, 2, page, limit)); len(lists) > 0 {
		return lists, nil
	}
	body, err := qqGet(qqClientSearchURL(keyword, 8, page, limit), cookie, qqSearchReferer)
	if err != nil {
		return nil, err
	}
	lists := albumsFromClientSearch(body)
	if len(lists) == 0 {
		return nil, fmt.Errorf("qq album search empty")
	}
	return lists, nil
}

func qqLegacySongSearchURL(keyword string, page, limit int) string {
	params := url.Values{}
	params.Set("w", keyword)
	params.Set("format", "json")
	params.Set("p", strconv.Itoa(page))
	params.Set("n", strconv.Itoa(limit))
	return qqLegacySearchURL + "?" + params.Encode()
}

func qqSmartboxURL(keyword string) string {
	params := url.Values{}
	params.Set("is_xml", "0")
	params.Set("format", "json")
	params.Set("key", keyword)
	params.Set("g_tk", "5381")
	params.Set("loginUin", "0")
	params.Set("hostUin", "0")
	params.Set("inCharset", "utf8")
	params.Set("outCharset", "utf-8")
	params.Set("platform", "yqq.json")
	params.Set("needNewCode", "0")
	return qqSmartboxURLBase + "?" + params.Encode()
}

func qqClientSearchURL(keyword string, searchType, page, limit int) string {
	params := url.Values{}
	params.Set("ct", "24")
	params.Set("qqmusic_ver", "1298")
	params.Set("new_json", "1")
	params.Set("remoteplace", "txt.yqq.song")
	params.Set("t", strconv.Itoa(searchType))
	params.Set("aggr", "1")
	params.Set("cr", "1")
	params.Set("catZhida", "1")
	params.Set("p", strconv.Itoa(page))
	params.Set("n", strconv.Itoa(limit))
	params.Set("w", keyword)
	params.Set("format", "json")
	params.Set("inCharset", "utf8")
	params.Set("outCharset", "utf-8")
	params.Set("platform", "yqq.json")
	params.Set("needNewCode", "0")
	return qqSongSearchURL + "?" + params.Encode()
}

func qqMusicuSearch(cookie, keyword string, searchType, page, limit int) []byte {
	req := map[string]any{
		"comm": map[string]any{
			"ct": 24, "cv": 0, "format": "json", "platform": "yqq.json",
		},
		"req": map[string]any{
			"method": "DoSearchForQQMusicDesktop",
			"module": "music.search.SearchCgiService",
			"param": map[string]any{
				"query":        keyword,
				"search_type":  searchType,
				"num_per_page": limit,
				"page_num":     page,
				"grp":          1,
			},
		},
	}
	body, err := qqPostJSON(qqMusicuURL, cookie, req)
	if err != nil {
		return nil
	}
	return body
}

func songsFromMusicu(body []byte) []model.Song {
	return songsFromList(qqWalkList(body, "req", "data", "body", "song", "list"))
}

func songsFromClientSearch(body []byte) []model.Song {
	return songsFromList(qqWalkList(body, "data", "song", "list"))
}

func songsFromSmartbox(body []byte) []model.Song {
	songs := songsFromList(qqWalkList(body, "data", "song", "itemlist"))
	if len(songs) == 0 {
		songs = songsFromList(qqWalkList(body, "data", "song", "list"))
	}
	return songs
}

func playlistsFromMusicu(body []byte) []model.Playlist {
	lists := playlistsFromList(qqWalkList(body, "req", "data", "body", "songlist", "list"))
	if len(lists) == 0 {
		lists = playlistsFromList(qqWalkList(body, "req", "data", "body", "playlist", "list"))
	}
	return lists
}

func playlistsFromClientSearch(body []byte) []model.Playlist {
	return playlistsFromList(qqWalkList(body, "data", "list"))
}

func albumsFromMusicu(body []byte) []model.Playlist {
	return albumsFromList(qqWalkList(body, "req", "data", "body", "album", "list"))
}

func albumsFromClientSearch(body []byte) []model.Playlist {
	return albumsFromList(qqWalkList(body, "data", "album", "list"))
}

func albumsFromSmartbox(body []byte) []model.Playlist {
	return albumsFromList(qqWalkList(body, "data", "album", "itemlist"))
}

func songsFromList(list []any) []model.Song {
	out := make([]model.Song, 0, len(list))
	for _, item := range list {
		m := asMap(item)
		if m == nil {
			continue
		}
		id := firstQQText(m, "mid", "songmid", "song_mid")
		name := firstQQText(m, "name", "songname", "title")
		if id == "" || name == "" {
			continue
		}
		album := asMap(m["album"])
		albumMid := firstQQText(album, "mid", "albumMid", "albumMID")
		if albumMid == "" {
			albumMid = firstQQText(m, "albummid", "albumMID", "album_mid")
		}
		albumName := firstQQText(album, "name", "title", "albumName")
		if albumName == "" {
			albumName = firstQQText(m, "albumname", "albumName")
		}
		cover := ""
		if albumMid != "" {
			cover = "https://y.gtimg.cn/music/photo_new/T002R300x300M000" + albumMid + ".jpg"
		}
		pay := asMap(m["pay"])
		vip := qqInt(pay["pay_play"]) == 1 || qqInt(pay["payplay"]) == 1 || qqInt(pay["pay_month"]) == 1
		out = append(out, model.Song{
			Source:   "qq",
			ID:       id,
			Name:     name,
			Artist:   joinQQSingers(m["singer"]),
			Album:    albumName,
			Duration: qqInt(m["interval"]),
			Cover:    cover,
			Link:     "https://y.qq.com/n/ryqq/songDetail/" + id,
			IsVIP:    vip,
			Extra: map[string]string{
				"songmid": id,
				"song_id": firstQQText(m, "id", "songid", "song_id"),
			},
		})
	}
	return out
}

func playlistsFromList(list []any) []model.Playlist {
	out := make([]model.Playlist, 0, len(list))
	for _, item := range list {
		m := asMap(item)
		if m == nil {
			continue
		}
		id := firstQQText(m, "dissid", "diss_id", "tid", "id")
		name := firstQQText(m, "dissname", "diss_name", "title", "name")
		if id == "" || name == "" {
			continue
		}
		cover := firstQQText(m, "imgurl", "cover", "logo")
		if strings.HasPrefix(cover, "http://") {
			cover = "https://" + strings.TrimPrefix(cover, "http://")
		}
		creator := asMap(m["creator"])
		out = append(out, model.Playlist{
			Source:      "qq",
			ID:          id,
			Name:        name,
			Cover:       cover,
			TrackCount:  qqInt(firstQQValue(m, "song_count", "songnum", "song_num", "songcnt")),
			PlayCount:   qqInt(firstQQValue(m, "listennum", "listen_num", "play_count")),
			Creator:     firstQQText(creator, "name"),
			Link:        "https://y.qq.com/n/ryqq/playlist/" + id,
		})
	}
	return out
}

func albumsFromList(list []any) []model.Playlist {
	out := make([]model.Playlist, 0, len(list))
	for _, item := range list {
		m := asMap(item)
		if m == nil {
			continue
		}
		id := firstQQText(m, "albumMID", "albumMid", "mid", "album_mid")
		name := firstQQText(m, "albumName", "name", "title")
		if id == "" || name == "" {
			continue
		}
		out = append(out, model.Playlist{
			Source:  "qq",
			ID:      id,
			Name:    name,
			Cover:   "https://y.gtimg.cn/music/photo_new/T002R300x300M000" + id + ".jpg",
			Creator: firstQQText(m, "singerName", "singer_name"),
			Link:    "https://y.qq.com/n/ryqq/albumDetail/" + id,
			Extra: map[string]string{
				"type":      "album",
				"album_mid": id,
				"album_id":  firstQQText(m, "albumID", "albumId", "id"),
			},
		})
	}
	return out
}

func qqWalkList(body []byte, path ...string) []any {
	if len(body) == 0 {
		return nil
	}
	var root any
	if err := json.Unmarshal(unwrapJSONP(body), &root); err != nil {
		return nil
	}
	cur := root
	for _, key := range path {
		m := asMap(cur)
		if m == nil {
			return nil
		}
		cur = m[key]
	}
	return asList(cur)
}

func unwrapJSONP(body []byte) []byte {
	s := strings.TrimSpace(string(body))
	if i := strings.IndexByte(s, '('); i >= 0 && strings.HasSuffix(s, ")") {
		return []byte(s[i+1 : len(s)-1])
	}
	return []byte(s)
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	list, _ := v.([]any)
	return list
}

func firstQQText(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, key := range keys {
		if s := qqText(m[key]); s != "" {
			return s
		}
	}
	return ""
}

func firstQQValue(m map[string]any, keys ...string) any {
	if m == nil {
		return nil
	}
	for _, key := range keys {
		if v, ok := m[key]; ok && v != nil {
			return v
		}
	}
	return nil
}

func qqText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case json.Number:
		return strings.TrimSpace(t.String())
	case float64:
		if t == 0 {
			return ""
		}
		return strconv.FormatInt(int64(t), 10)
	default:
		return strings.TrimSpace(fmt.Sprint(t))
	}
}

func qqInt(v any) int {
	switch t := v.(type) {
	case nil:
		return 0
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case json.Number:
		n, _ := t.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	default:
		n, _ := strconv.Atoi(qqText(t))
		return n
	}
}

func joinQQSingers(v any) string {
	list := asList(v)
	if len(list) == 0 {
		if s := qqText(v); s != "" {
			return s
		}
		return ""
	}
	names := make([]string, 0, len(list))
	for _, item := range list {
		m := asMap(item)
		name := firstQQText(m, "name")
		if name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, "、")
}

func qqGet(rawURL, cookie, referer string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	qqHeaders(req, cookie, referer)
	resp, err := qqHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func qqPostJSON(rawURL, cookie string, payload any) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, rawURL, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	qqHeaders(req, cookie, qqSearchReferer)
	req.Header.Set("Content-Type", "application/json")
	resp, err := qqHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func qqHeaders(req *http.Request, cookie, referer string) {
	req.Header.Set("User-Agent", qqSearchUA)
	req.Header.Set("Referer", referer)
	req.Header.Set("Origin", "https://y.qq.com")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if strings.TrimSpace(cookie) != "" {
		req.Header.Set("Cookie", cookie)
	}
}
