package main

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

type pagedSongs struct {
	Songs []model.Song
	Total int
}

var pagedHTTP = &http.Client{Timeout: 10 * time.Second}

var htmlTagRe = regexp.MustCompile(`(?i)</?[^>]+>`)

const pagedUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/127.0.0.0 Safari/537.36"

func searchPaged(source, cookie, keyword string, page, limit int) (pagedSongs, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return pagedSongs{}, fmt.Errorf("empty keyword")
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	var (
		result pagedSongs
		err    error
	)
	switch source {
	case "qq":
		result, err = searchQQSongsPaged(cookie, keyword, page, limit)
	case "kugou":
		result, err = searchKugouSongs(cookie, keyword, page, limit)
	case "kuwo":
		result, err = searchKuwoSongs(cookie, keyword, page, limit)
	case "bilibili":
		result, err = searchBilibiliSongs(cookie, keyword, page, limit)
	case "migu":
		result, err = searchMiguSongs(cookie, keyword, page, limit)
	case "fivesing":
		result, err = searchFivesingSongs(cookie, keyword, page, limit)
	default:
		return fallbackLibSearch(source, cookie, keyword, page, limit)
	}
	if err != nil || len(result.Songs) == 0 {
		if fallback, fbErr := fallbackLibSearch(source, cookie, keyword, page, limit); fbErr == nil && len(fallback.Songs) > 0 {
			return fallback, nil
		}
		if err != nil {
			return pagedSongs{}, err
		}
	}
	return result, nil
}

func fallbackLibSearch(source, cookie, keyword string, page, limit int) (pagedSongs, error) {
	fn := searchPagedFunc(source, cookie, page, limit)
	if fn == nil {
		return pagedSongs{}, fmt.Errorf("unsupported source")
	}
	songs, err := fn(keyword)
	if err != nil {
		return pagedSongs{}, err
	}
	offset := (page - 1) * limit
	return pagedSongs{Songs: songs, Total: inferSearchTotal(offset, len(songs), limit, 0)}, nil
}

func inferSearchTotal(offset, n, limit, reported int) int {
	if offset < 0 {
		offset = 0
	}
	if limit < 1 {
		limit = 1
	}
	total := reported
	if total < offset+n {
		total = offset + n
	}
	if n >= limit && reported <= offset+n {
		if total <= offset+n {
			total = offset + n + limit
		}
	}
	if n == 10 && limit > 10 && reported <= offset+n {
		if total <= offset+n {
			total = offset + n + limit
		}
	}
	return total
}

func searchKugouSongs(cookie, keyword string, page, limit int) (pagedSongs, error) {
	params := url.Values{}
	params.Set("keyword", keyword)
	params.Set("platform", "WebFilter")
	params.Set("format", "json")
	params.Set("page", strconv.Itoa(page))
	params.Set("pagesize", strconv.Itoa(limit))
	params.Set("userid", "-1")
	params.Set("clientver", "")
	params.Set("tag", "em")
	params.Set("filter", "2")
	params.Set("iscorrection", "1")
	params.Set("privilege_filter", "0")
	body, err := pagedGet("http://songsearch.kugou.com/song_search_v2?"+params.Encode(), cookie, "https://www.kugou.com/",
		"Mozilla/5.0 (Linux; Android 10; SM-G981B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/80.0.3987.162 Mobile Safari/537.36")
	if err != nil {
		return pagedSongs{}, err
	}
	return parseKugouSearch(body, page, limit)
}

func parseKugouSearch(body []byte, page, limit int) (pagedSongs, error) {
	list := asList(jsonWalk(body, "data", "lists"))
	songs := make([]model.Song, 0, len(list))
	for _, item := range list {
		m := asMap(item)
		if m == nil {
			continue
		}
		id := firstNonEmptyText(jsonText(m["FileHash"]), jsonText(m["HQFileHash"]), jsonText(m["SQFileHash"]))
		name := cleanSearchText(jsonText(m["SongName"]))
		if id == "" || name == "" {
			continue
		}
		cover := strings.Replace(jsonText(m["Image"]), "{size}", "240", 1)
		songs = append(songs, model.Song{
			Source:   "kugou",
			ID:       id,
			Name:     name,
			Artist:   cleanSearchText(jsonText(m["SingerName"])),
			Album:    cleanSearchText(jsonText(m["AlbumName"])),
			Duration: jsonInt(m["Duration"]),
			Cover:    cover,
			Link:     "https://www.kugou.com/song/#hash=" + id,
			Extra:    map[string]string{"hash": id, "album_id": jsonText(m["AlbumID"])},
		})
	}
	total := jsonInt(jsonWalk(body, "data", "total"))
	if total == 0 {
		total = jsonInt(jsonWalk(body, "data", "Total"))
	}
	offset := (page - 1) * limit
	return pagedSongs{Songs: songs, Total: inferSearchTotal(offset, len(songs), limit, total)}, nil
}

func searchKuwoSongs(cookie, keyword string, page, limit int) (pagedSongs, error) {
	params := url.Values{}
	params.Set("vipver", "1")
	params.Set("client", "kt")
	params.Set("ft", "music")
	params.Set("cluster", "0")
	params.Set("strategy", "2012")
	params.Set("encoding", "utf8")
	params.Set("rformat", "json")
	params.Set("mobi", "1")
	params.Set("issubtitle", "1")
	params.Set("show_copyright_off", "1")
	params.Set("pn", strconv.Itoa(page-1))
	params.Set("rn", strconv.Itoa(limit))
	params.Set("all", keyword)
	body, err := pagedGet("http://www.kuwo.cn/search/searchMusicBykeyWord?"+params.Encode(), cookie, "https://kuwo.cn/", pagedUA)
	if err != nil {
		return pagedSongs{}, err
	}
	return parseKuwoSearch(body, page, limit)
}

func parseKuwoSearch(body []byte, page, limit int) (pagedSongs, error) {
	list := asList(jsonWalk(body, "abslist"))
	songs := make([]model.Song, 0, len(list))
	for _, item := range list {
		m := asMap(item)
		if m == nil {
			continue
		}
		id := strings.TrimPrefix(firstNonEmptyText(jsonText(m["MUSICRID"]), jsonText(m["DC_TARGETID"])), "MUSIC_")
		name := jsonText(m["SONGNAME"])
		if id == "" || name == "" {
			continue
		}
		cover := firstNonEmptyText(jsonText(m["hts_MVPIC"]), jsonText(m["web_albumpic_short"]))
		if cover != "" && !strings.HasPrefix(cover, "http") {
			cover = "https://img2.kuwo.cn/star/albumcover/" + strings.TrimPrefix(cover, "/")
		}
		songs = append(songs, model.Song{
			Source:   "kuwo",
			ID:       id,
			Name:     name,
			Artist:   jsonText(m["ARTIST"]),
			Album:    jsonText(m["ALBUM"]),
			Duration: jsonInt(m["DURATION"]),
			Cover:    rewriteKuwoCover(cover),
			Link:     "http://www.kuwo.cn/play_detail/" + id,
			Extra:    map[string]string{"rid": id},
		})
	}
	total := jsonInt(jsonWalk(body, "TOTAL"))
	if total == 0 {
		total = jsonInt(jsonWalk(body, "total"))
	}
	offset := (page - 1) * limit
	return pagedSongs{Songs: songs, Total: inferSearchTotal(offset, len(songs), limit, total)}, nil
}

func searchBilibiliSongs(cookie, keyword string, page, limit int) (pagedSongs, error) {
	params := url.Values{}
	params.Set("search_type", "video")
	params.Set("keyword", keyword)
	params.Set("page", strconv.Itoa(page))
	params.Set("page_size", strconv.Itoa(limit))
	body, err := pagedGet("https://api.bilibili.com/x/web-interface/search/type?"+params.Encode(), cookie,
		"https://search.bilibili.com/", pagedUA)
	if err != nil {
		return pagedSongs{}, err
	}
	return parseBilibiliSearch(body, page, limit)
}

func parseBilibiliSearch(body []byte, page, limit int) (pagedSongs, error) {
	list := asList(jsonWalk(body, "data", "result"))
	songs := make([]model.Song, 0, len(list))
	for _, item := range list {
		m := asMap(item)
		if m == nil {
			continue
		}
		bvid := jsonText(m["bvid"])
		name := cleanSearchText(jsonText(m["title"]))
		if bvid == "" || name == "" {
			continue
		}
		cover := jsonText(m["pic"])
		if strings.HasPrefix(cover, "//") {
			cover = "https:" + cover
		}
		songs = append(songs, model.Song{
			Source:   "bilibili",
			ID:       bvid,
			Name:     name,
			Artist:   jsonText(m["author"]),
			Album:    bvid,
			Duration: parseClockDuration(jsonText(m["duration"])),
			Cover:    cover,
			Link:     "https://www.bilibili.com/video/" + bvid,
			Extra:    map[string]string{"bvid": bvid},
		})
	}
	total := jsonInt(jsonWalk(body, "data", "numResults"))
	if total == 0 {
		pages := jsonInt(jsonWalk(body, "data", "numPages"))
		if pages > 0 {
			total = pages * limit
		}
	}
	offset := (page - 1) * limit
	return pagedSongs{Songs: songs, Total: inferSearchTotal(offset, len(songs), limit, total)}, nil
}

func searchMiguSongs(cookie, keyword string, page, limit int) (pagedSongs, error) {
	params := url.Values{}
	params.Set("ua", "Android_migu")
	params.Set("version", "5.0.1")
	params.Set("text", keyword)
	params.Set("pageNo", strconv.Itoa(page))
	params.Set("pageSize", strconv.Itoa(limit))
	params.Set("searchSwitch", `{"song":1,"album":0,"singer":0,"tagSong":0,"mvSong":0,"songlist":0,"bestShow":1}`)
	body, err := pagedGet("http://pd.musicapp.migu.cn/MIGUM2.0/v1.0/content/search_all.do?"+params.Encode(), cookie,
		"http://music.migu.cn/", "Mozilla/5.0 (iPhone; CPU iPhone OS 9_1 like Mac OS X) AppleWebKit/601.1.46 (KHTML, like Gecko) Version/9.0 Mobile/13B143 Safari/601.1")
	if err != nil {
		return pagedSongs{}, err
	}
	return parseMiguSearch(body, page, limit)
}

func parseMiguSearch(body []byte, page, limit int) (pagedSongs, error) {
	list := asList(jsonWalk(body, "songResultData", "result"))
	songs := make([]model.Song, 0, len(list))
	for _, item := range list {
		m := asMap(item)
		if m == nil {
			continue
		}
		contentID := firstNonEmptyText(jsonText(m["contentId"]), jsonText(m["copyrightId"]), jsonText(m["id"]))
		name := firstNonEmptyText(jsonText(m["name"]), jsonText(m["songName"]))
		if contentID == "" || name == "" {
			continue
		}
		resourceType, formatType := miguFormat(m)
		id := contentID + "|" + resourceType + "|" + formatType
		songs = append(songs, model.Song{
			Source:   "migu",
			ID:       id,
			Name:     name,
			Artist:   joinNamedList(m["singers"], m["artists"], m["singer"]),
			Album:    firstNamed(m["albums"], jsonText(m["album"])),
			Duration: jsonInt(m["duration"]),
			Cover:    miguCover(m),
			Link:     "https://music.migu.cn/v3/music/song/" + contentID,
			Extra: map[string]string{
				"content_id":    contentID,
				"resource_type": resourceType,
				"format_type":   formatType,
			},
		})
	}
	total := jsonInt(jsonWalk(body, "songResultData", "totalCount"))
	offset := (page - 1) * limit
	return pagedSongs{Songs: songs, Total: inferSearchTotal(offset, len(songs), limit, total)}, nil
}

func searchFivesingSongs(cookie, keyword string, page, limit int) (pagedSongs, error) {
	params := url.Values{}
	params.Set("keyword", keyword)
	params.Set("sort", "1")
	params.Set("page", strconv.Itoa(page))
	params.Set("filter", "0")
	params.Set("type", "0")
	body, err := pagedGet("http://search.5sing.kugou.com/home/json?"+params.Encode(), cookie, "http://5sing.kugou.com/", pagedUA)
	if err != nil {
		return pagedSongs{}, err
	}
	return parseFivesingSearch(body, page, limit)
}

func parseFivesingSearch(body []byte, page, limit int) (pagedSongs, error) {
	list := asList(jsonWalk(body, "list"))
	songs := make([]model.Song, 0, len(list))
	for _, item := range list {
		m := asMap(item)
		if m == nil {
			continue
		}
		songID := jsonText(m["songId"])
		kind := firstNonEmptyText(jsonText(m["typeEname"]), "yc")
		name := cleanSearchText(jsonText(m["songName"]))
		if songID == "" || name == "" {
			continue
		}
		songs = append(songs, model.Song{
			Source: "fivesing",
			ID:     songID + "|" + kind,
			Name:   name,
			Artist: cleanSearchText(jsonText(m["singer"])),
			Link:   "http://5sing.kugou.com/" + kind + "/" + songID + ".html",
			Extra:  map[string]string{"songid": songID, "songtype": kind},
		})
	}
	total := jsonInt(jsonWalk(body, "pageInfo", "totalCount"))
	if total == 0 {
		total = jsonInt(jsonWalk(body, "total"))
	}
	offset := (page - 1) * limit
	return pagedSongs{Songs: songs, Total: inferSearchTotal(offset, len(songs), limit, total)}, nil
}

func pagedGet(rawURL, cookie, referer, ua string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if ua == "" {
		ua = pagedUA
	}
	req.Header.Set("User-Agent", ua)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if strings.TrimSpace(cookie) != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := pagedHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func jsonWalk(body []byte, path ...string) any {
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
	return cur
}

func jsonInt(v any) int {
	return qqInt(v)
}

func jsonText(v any) string {
	return strings.TrimSpace(qqText(v))
}

func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func cleanSearchText(value string) string {
	value = html.UnescapeString(value)
	value = htmlTagRe.ReplaceAllString(value, "")
	return strings.TrimSpace(value)
}

func parseClockDuration(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	parts := strings.Split(s, ":")
	if len(parts) == 1 {
		n, _ := strconv.Atoi(s)
		return n
	}
	sec := 0
	for _, part := range parts {
		n, _ := strconv.Atoi(strings.TrimSpace(part))
		sec = sec*60 + n
	}
	return sec
}

func rewriteKuwoCover(cover string) string {
	cover = strings.TrimSpace(cover)
	if cover == "" {
		return ""
	}
	return strings.Replace(cover, "kwcdn.kuwo.cn", "kuwo.cn", 1)
}

func joinNamedList(values ...any) string {
	names := make([]string, 0, 4)
	seen := map[string]bool{}
	for _, value := range values {
		if s := jsonText(value); s != "" && !seen[s] {
			for _, part := range strings.Split(s, "|") {
				part = strings.TrimSpace(part)
				if part == "" || seen[part] {
					continue
				}
				seen[part] = true
				names = append(names, part)
			}
			continue
		}
		for _, item := range asList(value) {
			m := asMap(item)
			if m == nil {
				continue
			}
			name := jsonText(m["name"])
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}
	return strings.Join(names, " / ")
}

func firstNamed(list any, fallback string) string {
	for _, item := range asList(list) {
		m := asMap(item)
		if m == nil {
			continue
		}
		name := jsonText(m["name"])
		if name != "" {
			return name
		}
	}
	return fallback
}

func miguFormat(m map[string]any) (string, string) {
	for _, key := range []string{"rateFormats", "audioFormats"} {
		for _, item := range asList(m[key]) {
			fm := asMap(item)
			resource := firstNonEmptyText(jsonText(fm["resourceType"]), "2")
			format := firstNonEmptyText(jsonText(fm["formatType"]), "PQ")
			return resource, format
		}
	}
	return "2", "PQ"
}

func miguCover(m map[string]any) string {
	for _, key := range []string{"imgItems", "albumImgs"} {
		for _, item := range asList(m[key]) {
			img := jsonText(asMap(item)["img"])
			if img == "" {
				continue
			}
			if strings.HasPrefix(img, "//") {
				return "https:" + img
			}
			return img
		}
	}
	return firstNonEmptyText(jsonText(m["img1"]), jsonText(m["img2"]), jsonText(m["img3"]))
}
