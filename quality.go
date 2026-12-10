package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/kugou"
	"github.com/guohuiyuan/music-lib/model"
	"github.com/guohuiyuan/music-lib/netease"
)

// Quality-aware stream lookup (2026-12-10). The plugin passes the quality the
// listener picked as /url?quality=<level>; the answer carries the level the
// platform actually granted in "level", so the client can show it.
//
// Levels use NetEase's names, the client's own menu values:
// standard < higher < exhigh < lossless < hires < jyeffect < sky < jymaster.
// Without a quality parameter /url keeps its old behaviour (and says nothing
// about the level), so an old plugin build is unaffected.

var qualityOrder = []string{"standard", "higher", "exhigh", "lossless", "hires", "jyeffect", "sky", "jymaster"}

// normQuality maps a requested level to one of qualityOrder, or "" when unknown.
func normQuality(raw string) string {
	q := strings.ToLower(strings.TrimSpace(raw))
	for _, known := range qualityOrder {
		if q == known {
			return q
		}
	}
	return ""
}

// qualityRank is the position in qualityOrder, -1 when unknown.
func qualityRank(level string) int {
	q := normQuality(level)
	for i, known := range qualityOrder {
		if q == known {
			return i
		}
	}
	return -1
}

// qualityLadder lists the requested level and every lower one, best first.
func qualityLadder(level string) []string {
	r := qualityRank(level)
	if r < 0 {
		return nil
	}
	out := make([]string, 0, r+1)
	for i := r; i >= 0; i-- {
		out = append(out, qualityOrder[i])
	}
	return out
}

// qualityURL resolves a stream at most as good as level, walking down while the
// account has no right to a step. It returns the URL and the level granted.
func qualityURL(source, cookie, id string, song *model.Song, level string) (string, string, bool, error) {
	switch source {
	case "netease":
		return neteaseQualityURL(cookie, id, level)
	case "qq":
		u, got, err := qqPlayURLAt(cookie, song, qqQualityFiles(level))
		return u, got, false, err
	case "kugou":
		u, got, err := kugouQualityURL(cookie, id, level)
		return u, got, false, err
	}
	return "", "", false, errUnsupportedQuality
}

var errUnsupportedQuality = errors.New("quality selection not supported for this source")

// ── NetEase ────────────────────────────────────────────────────────────────

// neteaseLevelReply is one data[] entry of song/enhance/player/url/v1.
type neteaseLevelReply struct {
	URL           string          `json:"url"`
	Code          int             `json:"code"`
	Level         string          `json:"level"`
	Br            int             `json:"br"`
	FreeTrialInfo json.RawMessage `json:"freeTrialInfo"`
}

func (r neteaseLevelReply) trial() bool {
	t := strings.TrimSpace(string(r.FreeTrialInfo))
	return t != "" && t != "null"
}

// neteaseQualityURL asks player/url/v1 for the level. NetEase answers with the
// best step the account may have at or below it and names that step in
// data[].level, so one call usually settles it; a step with no URL at all
// (copyright of that file) moves on to the next lower one.
func neteaseQualityURL(cookie, id, level string) (string, string, bool, error) {
	var lastErr error
	sawTrial := ""
	for _, step := range qualityLadder(level) {
		reply, err := neteaseLevelEAPI(cookie, id, step)
		if err != nil || reply == nil || reply.URL == "" {
			if err != nil {
				lastErr = err
			}
			reply, err = neteaseLevelWeAPI(cookie, id, step)
		}
		if err != nil {
			lastErr = err
			continue
		}
		if reply == nil || strings.TrimSpace(reply.URL) == "" {
			continue
		}
		got := normQuality(reply.Level)
		if got == "" {
			got = levelFromBitrate(reply.Br)
		}
		if reply.trial() {
			// A 30 s preview: keep looking for a full lower step, remember it as a last resort.
			if sawTrial == "" {
				sawTrial = reply.URL
			}
			continue
		}
		return reply.URL, got, false, nil
	}
	if sawTrial != "" {
		return sawTrial, "", true, nil
	}
	if lastErr == nil {
		lastErr = errors.New("netease: no stream at any quality")
	}
	return "", "", false, lastErr
}

func neteaseLevelEAPI(cookie, id, level string) (*neteaseLevelReply, error) {
	idNum, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid netease id %q", id)
	}
	header := `{"os":"pc","appver":"","osver":"","deviceId":"pyncm!","requestId":"12345678"}`
	payload, _ := json.Marshal(map[string]interface{}{
		"ids": []int64{idNum}, "level": level, "encodeType": "flac", "header": header,
	})
	form := url.Values{}
	form.Set("params", netease.EncryptEApi(netease.DownloadEAPI, string(payload)))
	return neteasePostLevel(netease.DownloadEAPI, form, cookie)
}

func neteaseLevelWeAPI(cookie, id, level string) (*neteaseLevelReply, error) {
	payload, _ := json.Marshal(map[string]interface{}{
		"ids": "[" + strings.TrimSpace(id) + "]", "level": level, "encodeType": "aac", "csrf_token": "",
	})
	params, encSecKey := netease.EncryptWeApi(string(payload))
	form := url.Values{}
	form.Set("params", params)
	form.Set("encSecKey", encSecKey)
	return neteasePostLevel("https://music.163.com/weapi/song/enhance/player/url/v1", form, cookie)
}

var neteaseHTTP = &http.Client{Timeout: 10 * time.Second}

func neteasePostLevel(endpoint string, form url.Values, cookie string) (*neteaseLevelReply, error) {
	req, err := http.NewRequest("POST", endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", netease.Referer)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", qqSearchUA)
	if strings.TrimSpace(cookie) != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := neteaseHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		Code int                 `json:"code"`
		Data []neteaseLevelReply `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("netease url json: %w", err)
	}
	if len(parsed.Data) == 0 {
		return nil, fmt.Errorf("netease url: empty data (code %d)", parsed.Code)
	}
	return &parsed.Data[0], nil
}

// levelFromBitrate names a step from a bit rate in bit/s (or kbit/s).
func levelFromBitrate(br int) string {
	if br <= 0 {
		return ""
	}
	if br < 10000 { // kbit/s
		br *= 1000
	}
	switch {
	case br >= 1500000:
		return "hires"
	case br >= 700000:
		return "lossless"
	case br >= 250000:
		return "exhigh"
	case br >= 160000:
		return "higher"
	default:
		return "standard"
	}
}

// ── QQ Music ───────────────────────────────────────────────────────────────

// qqFile is one vkey filename pattern: prefix + mid + mid + "." + ext.
type qqFile struct {
	prefix, ext, level string
}

var qqFilesBest = []qqFile{
	{"AI00", "flac", "jymaster"}, // 臻品母带
	{"RS01", "flac", "hires"},    // Hi-Res
	{"F000", "flac", "lossless"}, // SQ
	{"M800", "mp3", "exhigh"},    // HQ 320k
	{"M500", "mp3", "standard"},  // 128k
}

// qqDefaultFiles is the request /url made before quality selection existed.
var qqDefaultFiles = []qqFile{{"M800", "mp3", ""}, {"M500", "mp3", ""}}

// qqQualityFiles lists the files at or below level, best first. QQ has no
// 192k step, so 较高 asks for the 128k file, the step below 320k.
func qqQualityFiles(level string) []qqFile {
	r := qualityRank(level)
	if r < 0 {
		return qqDefaultFiles
	}
	out := make([]qqFile, 0, len(qqFilesBest))
	for _, f := range qqFilesBest {
		if qualityRank(f.level) <= r {
			out = append(out, f)
		}
	}
	return out
}

// ── KuGou ──────────────────────────────────────────────────────────────────

// kugouQualityURL picks the file hash for the step: KuGou keeps one file per
// quality (128k hash, 320k hq_hash, lossless sq_hash, Hi-Res res_hash) and the
// library returns whatever it can fetch for one hash. Lossless and above take
// the library's own best-first route; the level granted is then read off the
// file (extension, else size against duration).
func kugouQualityURL(cookie, id, level string) (string, string, error) {
	k := kugou.New(cookie)
	song, err := k.Parse(id)
	if err != nil || song == nil {
		song = &model.Song{ID: id, Source: "kugou"}
	}
	if song.Source == "" {
		song.Source = "kugou"
	}
	extra := song.Extra
	if extra == nil {
		extra = map[string]string{}
	}
	type step struct {
		hash, level string
	}
	var steps []step
	r := qualityRank(level)
	if r >= qualityRank("hires") {
		steps = append(steps, step{extra["res_hash"], "hires"})
	}
	if r >= qualityRank("lossless") {
		steps = append(steps, step{extra["sq_hash"], "lossless"})
	}
	if r >= qualityRank("higher") {
		steps = append(steps, step{extra["hq_hash"], "exhigh"}, step{extra["ogg_320_hash"], "exhigh"})
	}
	steps = append(steps, step{extra["file_hash"], "standard"}, step{extra["ogg_128_hash"], "standard"})
	var lastErr error
	tried := map[string]bool{}
	for _, s := range steps {
		h := strings.ToLower(strings.TrimSpace(s.hash))
		if h == "" || tried[h] {
			continue
		}
		tried[h] = true
		u, err := k.GetDownloadURL(&model.Song{ID: h, Source: "kugou", Duration: song.Duration})
		if err != nil || strings.TrimSpace(u) == "" {
			lastErr = err
			continue
		}
		got := s.level
		if guess := levelFromFile(u, song.Duration); guess != "" && qualityRank(guess) < qualityRank(got) {
			got = guess // the file is worse than its slot promised
		}
		return u, got, nil
	}
	// No per-quality hashes (parse failed): the song's own id, as before.
	u, err := k.GetDownloadURL(&model.Song{ID: id, Source: "kugou", Duration: song.Duration})
	if err == nil && strings.TrimSpace(u) != "" {
		return u, levelFromFile(u, song.Duration), nil
	}
	if err == nil {
		err = lastErr
	}
	if err == nil {
		err = errors.New("kugou: no stream at any quality")
	}
	return "", "", err
}

var probeHTTP = &http.Client{Timeout: 5 * time.Second}

// levelFromFile names the step of a stream: lossless by extension, else the
// bit rate from its Content-Length over the song's duration. "" when unknown.
func levelFromFile(streamURL string, durationSec int) string {
	if u, err := url.Parse(streamURL); err == nil {
		switch strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), ".")) {
		case "flac", "ape", "wav":
			return "lossless"
		}
	}
	if durationSec <= 0 {
		return ""
	}
	req, err := http.NewRequest("HEAD", streamURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", qqSearchUA)
	resp, err := probeHTTP.Do(req)
	if err != nil {
		return ""
	}
	resp.Body.Close()
	if resp.ContentLength <= 0 {
		return ""
	}
	return levelFromBitrate(int(resp.ContentLength * 8 / int64(durationSec)))
}

// ── /account ───────────────────────────────────────────────────────────────

// accountInfo is what the account pill shows for a logged-in platform.
type accountInfo struct {
	Name   string `json:"name,omitempty"`
	Avatar string `json:"avatar,omitempty"`
	VIP    bool   `json:"vip"`
}

func handleAccount(w http.ResponseWriter, r *http.Request) {
	src := sourceOf(r)
	cookie := cookieOf(r)
	if cookie == "" {
		writeJSON(w, 400, envelope{OK: false, Error: "missing cookie"})
		return
	}
	var info *accountInfo
	var err error
	switch src {
	case "qq":
		info, err = qqAccount(cookie)
	case "kugou":
		info, err = kugouAccount(cookie)
	default:
		writeJSON(w, 400, envelope{OK: false, Error: "unsupported source"})
		return
	}
	if err != nil || info == nil {
		msg := "account lookup failed"
		if err != nil {
			msg = err.Error()
		}
		writeJSON(w, 502, envelope{OK: false, Error: msg})
		return
	}
	writeJSON(w, 200, envelope{OK: true, Name: info.Name, Avatar: info.Avatar, VIP: info.VIP})
}

// qqVipProbeMid is a track QQ streams in 128k to paying members only (the
// library's own probe), so a URL for it means the account is a member.
const qqVipProbeMid = "004YZbkL2MNHoY"

var qqNumericUIN = regexp.MustCompile(`^[1-9][0-9]{4,11}$`)

func qqAccount(cookie string) (*accountInfo, error) {
	uin := qqCookieUIN(cookie)
	if uin == "" || qqMusicKey(cookie) == "" {
		return nil, errors.New("qq: not logged in")
	}
	info := &accountInfo{}
	if nick, pic, err := qqProfile(cookie, uin); err == nil {
		info.Name = nick
		info.Avatar = pic
	}
	if info.Avatar == "" && qqNumericUIN.MatchString(uin) {
		info.Avatar = "https://q1.qlogo.cn/g?b=qq&nk=" + uin + "&s=140"
	}
	if u, _, err := qqPlayURLAt(cookie, &model.Song{ID: qqVipProbeMid, Source: "qq"},
		[]qqFile{{"M500", "mp3", "standard"}}); err == nil && u != "" {
		info.VIP = true
	}
	info.Avatar = httpsURL(info.Avatar)
	return info, nil
}

// qqProfile reads the nickname and avatar from the profile homepage.
func qqProfile(cookie, uin string) (string, string, error) {
	q := url.Values{}
	q.Set("format", "json")
	q.Set("cid", "205360838")
	q.Set("userid", uin)
	q.Set("reqfrom", "1")
	q.Set("reqtype", "0")
	req, _ := http.NewRequest("GET", "https://c.y.qq.com/rsc/fcgi-bin/fcg_get_profile_homepage.fcg?"+q.Encode(), nil)
	req.Header.Set("User-Agent", qqSearchUA)
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("Cookie", cookie)
	resp, err := qqHTTP.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		Code int `json:"code"`
		Data struct {
			Creator struct {
				Nick    string `json:"nick"`
				Headpic string `json:"headpic"`
			} `json:"creator"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", "", fmt.Errorf("qq profile json: %w", err)
	}
	if parsed.Code != 0 {
		return "", "", fmt.Errorf("qq profile code %d", parsed.Code)
	}
	return strings.TrimSpace(parsed.Data.Creator.Nick), strings.TrimSpace(parsed.Data.Creator.Headpic), nil
}

func kugouAccount(cookie string) (*accountInfo, error) {
	k := kugou.New(cookie)
	info := &accountInfo{}
	vip, err := k.IsVipAccount()
	if err != nil {
		return nil, err
	}
	info.VIP = vip
	// The member endpoint also names the user on most accounts; read what is there.
	if name, pic := kugouRoleProfile(cookie); name != "" || pic != "" {
		info.Name = name
		info.Avatar = httpsURL(pic)
	}
	if info.Name == "" {
		if lists, err := k.GetUserPlaylists(1, 10); err == nil {
			for _, l := range lists {
				if c := strings.TrimSpace(l.Creator); c != "" {
					info.Name = c
					break
				}
			}
		}
	}
	return info, nil
}

// kugouRoleProfile reads a nickname / avatar from vip.kugou.com's role info,
// whichever of the usual field names it carries. Empty when it has none.
func kugouRoleProfile(cookie string) (string, string) {
	req, _ := http.NewRequest("GET", "https://vip.kugou.com/recharge/roleinfo", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Cookie", cookie)
	resp, err := probeHTTP.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var root map[string]interface{}
	if json.Unmarshal(body, &root) != nil {
		return "", ""
	}
	if data, ok := root["data"].(map[string]interface{}); ok {
		root = data
	}
	return firstString(root, "nickname", "nick_name", "nick", "username"),
		firstString(root, "pic", "user_pic", "avatar", "img", "headimg")
}

func firstString(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// httpsURL makes protocol-relative and http image addresses https.
func httpsURL(u string) string {
	u = strings.TrimSpace(u)
	switch {
	case strings.HasPrefix(u, "//"):
		return "https:" + u
	case strings.HasPrefix(u, "http://"):
		return "https://" + u[len("http://"):]
	}
	return u
}
