package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

// The library's QQ QR login stops at graph.qq.com and never exchanges the
// result for a QQ Music key, so every stored login has an empty qm_keyst and
// QQ answers vkey requests with 104009. This file finishes the exchange.

const (
	qqQRCheckURL      = "https://ssl.ptlogin2.qq.com/ptqrlogin"
	qqAuthorizeURL    = "https://graph.qq.com/oauth2.0/authorize"
	qqConnectClientID = "100497308"
	qqConnectRedirect = "https://y.qq.com/portal/wx_redirect.html?login_type=1&surl=https://y.qq.com/"
	qqStreamHost      = "https://ws.stream.qqmusic.qq.com/"
)

var (
	qqQRReply = regexp.MustCompile(`'([^']*)'`)
	qqCodeRe  = regexp.MustCompile(`[?&]code=([^&#]+)`)
)

// qqGTK is the g_tk hash QQ derives from a skey / music key.
func qqGTK(key string) int {
	h := 5381
	for _, c := range key {
		h += (h << 5) + int(c)
	}
	return h & 0x7fffffff
}

func qqCookieField(cookie, name string) string {
	for _, part := range strings.Split(cookie, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 && strings.TrimSpace(kv[0]) == name {
			return strings.TrimSpace(kv[1])
		}
	}
	return ""
}

// qqMusicKey returns the QQ Music key stored in a cookie, or "".
func qqMusicKey(cookie string) string {
	if v := qqCookieField(cookie, "qm_keyst"); v != "" {
		return v
	}
	return qqCookieField(cookie, "qqmusic_key")
}

func qqCookieUIN(cookie string) string {
	for _, name := range []string{"wxuin", "uin", "musicid", "p_uin", "superuin"} {
		v := strings.TrimLeft(strings.TrimPrefix(qqCookieField(cookie, name), "o"), "0")
		if v != "" {
			return v
		}
	}
	return ""
}

func qqNumString(v interface{}) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t > 0 {
			return strconv.FormatInt(int64(t), 10)
		}
	}
	return ""
}

func joinQQCookies(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k, v := range m {
		if k != "" && v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+m[k])
	}
	return strings.Join(parts, "; ")
}

func qqCheckQRLogin(key string) (*model.QRLoginResult, error) {
	values, err := url.ParseQuery(key)
	if err != nil {
		return nil, err
	}
	qrsig := strings.TrimSpace(values.Get("qrsig"))
	if qrsig == "" {
		return nil, fmt.Errorf("qq qr login key missing qrsig")
	}
	jar, _ := cookiejar.New(nil)
	ptURL, _ := url.Parse(qqQRCheckURL)
	jar.SetCookies(ptURL, []*http.Cookie{{Name: "qrsig", Value: qrsig}})
	client := &http.Client{Jar: jar, Timeout: 15 * time.Second}

	params := url.Values{}
	params.Set("u1", "https://graph.qq.com/oauth2.0/login_jump")
	params.Set("ptqrtoken", strconv.Itoa(qqGTKHash33(qrsig)))
	params.Set("ptredirect", "100")
	params.Set("h", "1")
	params.Set("t", "1")
	params.Set("g", "1")
	params.Set("from_ui", "1")
	params.Set("ptlang", "2052")
	params.Set("action", fmt.Sprintf("0-0-%d", time.Now().UnixMilli()))
	params.Set("js_ver", "21072115")
	params.Set("js_type", "1")
	params.Set("login_sig", "")
	params.Set("pt_uistyle", "40")
	params.Set("aid", "716027609")
	params.Set("daid", "383")
	params.Set("pt_3rd_aid", qqConnectClientID)
	params.Set("has_onekey", "1")
	params.Set("pttype", "1")
	params.Set("service", "ptqrlogin")
	params.Set("nodirect", "0")

	req, _ := http.NewRequest("GET", qqQRCheckURL+"?"+params.Encode(), nil)
	req.Header.Set("User-Agent", qqSearchUA)
	req.Header.Set("Referer", "https://xui.ptlogin2.qq.com/")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	code, message, redirect := "", string(raw), ""
	if m := qqQRReply.FindAllStringSubmatch(string(raw), -1); len(m) >= 5 {
		code, message, redirect = m[0][1], m[4][1], m[2][1]
	}
	result := &model.QRLoginResult{Source: "qq", Key: key, Message: message, Extra: map[string]string{"code": code}}
	switch code {
	case "0":
	case "65":
		result.Status = model.QRLoginStatusExpired
		return result, nil
	case "66":
		result.Status = model.QRLoginStatusWaiting
		return result, nil
	case "67":
		result.Status = model.QRLoginStatusScanned
		return result, nil
	default:
		result.Status = model.QRLoginStatusFailed
		return result, nil
	}

	cookies, err := qqExchangeMusicKey(client, jar, redirect)
	if err != nil {
		result.Status = model.QRLoginStatusFailed
		result.Message = "QQ音乐授权失败: " + err.Error()
		return result, nil
	}
	result.Status = model.QRLoginStatusSuccess
	result.Cookies = cookies
	result.Cookie = joinQQCookies(cookies)
	return result, nil
}

func qqGTKHash33(s string) int {
	h := 0
	for _, c := range s {
		h += (h << 5) + int(c)
	}
	return h & 0x7fffffff
}

// qqExchangeMusicKey follows the ptlogin redirect, authorises the QQ Music
// app on graph.qq.com and swaps the OAuth code for a music key.
func qqExchangeMusicKey(client *http.Client, jar http.CookieJar, redirect string) (map[string]string, error) {
	if redirect == "" {
		return nil, fmt.Errorf("missing check_sig redirect")
	}
	req, _ := http.NewRequest("GET", redirect, nil)
	req.Header.Set("User-Agent", qqSearchUA)
	req.Header.Set("Referer", "https://xui.ptlogin2.qq.com/")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	resp.Body.Close()

	pSkey := ""
	for _, host := range []string{"https://graph.qq.com", "https://ptlogin2.graph.qq.com", "https://y.qq.com", "https://qq.com"} {
		u, _ := url.Parse(host)
		for _, c := range jar.Cookies(u) {
			if c.Name == "p_skey" && c.Value != "" {
				pSkey = c.Value
			}
		}
		if pSkey != "" {
			break
		}
	}
	if pSkey == "" {
		return nil, fmt.Errorf("p_skey missing after check_sig")
	}

	form := url.Values{}
	form.Set("response_type", "code")
	form.Set("client_id", qqConnectClientID)
	form.Set("redirect_uri", qqConnectRedirect)
	form.Set("scope", "get_user_info,get_app_friends")
	form.Set("state", "state")
	form.Set("switch", "")
	form.Set("from_ptlogin", "1")
	form.Set("src", "1")
	form.Set("update_auth", "1")
	form.Set("openapi", "1010_1030")
	form.Set("g_tk", strconv.Itoa(qqGTK(pSkey)))
	form.Set("auth_time", strconv.FormatInt(time.Now().UnixMilli(), 10))
	form.Set("ui", fmt.Sprintf("%d", time.Now().UnixNano()))

	noFollow := &http.Client{Jar: jar, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	areq, _ := http.NewRequest("POST", qqAuthorizeURL, strings.NewReader(form.Encode()))
	areq.Header.Set("User-Agent", qqSearchUA)
	areq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	areq.Header.Set("Referer", "https://graph.qq.com/oauth2.0/show?which=Login&display=pc&client_id="+
		qqConnectClientID+"&response_type=code&redirect_uri="+url.QueryEscape(qqConnectRedirect))
	aresp, err := noFollow.Do(areq)
	if err != nil {
		return nil, err
	}
	aresp.Body.Close()
	m := qqCodeRe.FindStringSubmatch(aresp.Header.Get("Location"))
	if m == nil {
		return nil, fmt.Errorf("authorize returned no code (http %d)", aresp.StatusCode)
	}
	oauthCode, _ := url.QueryUnescape(m[1])

	payload, _ := json.Marshal(map[string]interface{}{
		"comm": map[string]interface{}{"g_tk": 5381, "platform": "yqq", "ct": 24, "cv": 0},
		"req": map[string]interface{}{
			"module": "QQConnectLogin.LoginServer",
			"method": "QQLogin",
			"param":  map[string]string{"code": oauthCode},
		},
	})
	lreq, _ := http.NewRequest("POST", qqMusicuURL, bytes.NewReader(payload))
	lreq.Header.Set("User-Agent", qqSearchUA)
	lreq.Header.Set("Referer", qqConnectRedirect)
	lreq.Header.Set("Origin", "https://y.qq.com")
	lreq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	lreq.Header.Set("Cookie", "login_type=1")
	lresp, err := qqHTTP.Do(lreq)
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(lresp.Body)
	lresp.Body.Close()

	var parsed struct {
		Req struct {
			Code int                    `json:"code"`
			Data map[string]interface{} `json:"data"`
		} `json:"req"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("QQLogin json: %w", err)
	}
	musicKey := qqNumString(parsed.Req.Data["musickey"])
	musicID := qqNumString(parsed.Req.Data["musicid"])
	if musicID == "" {
		musicID = qqNumString(parsed.Req.Data["str_musicid"])
	}
	if parsed.Req.Code != 0 || musicKey == "" || musicID == "" {
		return nil, fmt.Errorf("QQLogin code %d without music key", parsed.Req.Code)
	}
	return map[string]string{
		"uin":           musicID,
		"musicid":       musicID,
		"qm_keyst":      musicKey,
		"qqmusic_key":   musicKey,
		"login_type":    "1",
		"refresh_key":   qqNumString(parsed.Req.Data["refresh_key"]),
		"refresh_token": qqNumString(parsed.Req.Data["refresh_token"]),
	}, nil
}

// qqPlayURL asks QQ for a stream URL using the account's music key.
func qqPlayURL(cookie string, song *model.Song) (string, error) {
	u, _, err := qqPlayURLAt(cookie, song, qqDefaultFiles)
	return u, err
}

// qqPlayURLAt asks for the files in order (best first) and returns the first
// one QQ grants, with that file's level ("" for the pre-quality default list).
func qqPlayURLAt(cookie string, song *model.Song, files []qqFile) (string, string, error) {
	mid := song.ID
	if song.Extra != nil && song.Extra["songmid"] != "" {
		mid = song.Extra["songmid"]
	}
	key := qqMusicKey(cookie)
	uin := qqCookieUIN(cookie)
	if key == "" || uin == "" {
		return "", "", fmt.Errorf("QQ音乐登录缺少音乐密钥，请重新扫码登录")
	}
	gtk := qqGTK(key)
	filenames := make([]string, 0, len(files))
	mids := make([]string, 0, len(files))
	types := make([]int, 0, len(files))
	for _, f := range files {
		filenames = append(filenames, f.prefix+mid+mid+"."+f.ext)
		mids = append(mids, mid)
		types = append(types, 0)
	}
	uinNum, _ := strconv.ParseInt(uin, 10, 64)
	payload, _ := json.Marshal(map[string]interface{}{
		"comm": map[string]interface{}{
			"cv": 4747474, "ct": 24, "format": "json", "inCharset": "utf-8", "outCharset": "utf-8",
			"notice": 0, "platform": "yqq.json", "needNewCode": 1,
			"uin": uinNum, "authst": key, "g_tk": gtk, "g_tk_new_20200303": gtk,
		},
		"req_1": map[string]interface{}{
			"module": "music.vkey.GetVkey",
			"method": "UrlGetVkey",
			"param": map[string]interface{}{
				"guid":    strconv.FormatInt(time.Now().UnixNano()%9000000000+1000000000, 10),
				"songmid": mids, "songtype": types,
				"uin": uin, "loginflag": 1, "platform": "20", "filename": filenames,
			},
		},
	})
	req, _ := http.NewRequest("POST", qqMusicuURL, bytes.NewReader(payload))
	req.Header.Set("User-Agent", qqSearchUA)
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookie)
	resp, err := qqHTTP.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var parsed struct {
		Req1 struct {
			Data struct {
				Retcode int `json:"retcode"`
				Info    []struct {
					Filename string `json:"filename"`
					Purl     string `json:"purl"`
				} `json:"midurlinfo"`
			} `json:"data"`
		} `json:"req_1"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", "", fmt.Errorf("qq vkey json: %w", err)
	}
	for i, want := range filenames {
		for _, info := range parsed.Req1.Data.Info {
			if info.Filename == want && info.Purl != "" {
				return qqStreamHost + info.Purl, files[i].level, nil
			}
		}
	}
	if parsed.Req1.Data.Retcode != 0 {
		return "", "", fmt.Errorf("QQ取链失败(retcode %d)，登录可能已失效", parsed.Req1.Data.Retcode)
	}
	return "", "", fmt.Errorf("no valid download url found or vip required")
}
