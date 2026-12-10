package main

import (
	"os"
	"testing"
)

func TestQQSongsKeepVipHits(t *testing.T) {
	body := []byte(`{
		"req":{"data":{"body":{"song":{"list":[
			{"mid":"0039MnYb0qxYhV","name":"晴天","interval":269,
			 "singer":[{"name":"周杰伦"}],
			 "album":{"mid":"000MkMni19LlIA","name":"叶惠美"},
			 "pay":{"pay_play":1,"pay_month":1}}
		]}}}}
	}`)
	songs := songsFromMusicu(body)
	if len(songs) != 1 {
		t.Fatalf("songs=%d", len(songs))
	}
	if songs[0].Name != "晴天" || songs[0].Artist != "周杰伦" {
		t.Fatalf("hit=%s %s", songs[0].Name, songs[0].Artist)
	}
	if songs[0].ID != "0039MnYb0qxYhV" {
		t.Fatalf("id=%s", songs[0].ID)
	}
	if !songs[0].IsVIP {
		t.Fatal("vip flag should stay on the row, not drop the song")
	}
	if songs[0].Cover == "" {
		t.Fatal("album cover")
	}
}

func TestQQSmartboxKeepsJayChou(t *testing.T) {
	body := []byte(`{"code":0,"data":{"song":{"itemlist":[
		{"mid":"0039MnYb0qxYhV","name":"晴天","singer":"周杰伦"}
	]},"album":{"itemlist":[
		{"mid":"000MkMni19LlIA","name":"叶惠美","singer":"周杰伦"}
	]}}}`)
	songs := songsFromSmartbox(body)
	if len(songs) != 1 || songs[0].Artist != "周杰伦" {
		t.Fatalf("songs=%v", songs)
	}
	albums := albumsFromSmartbox(body)
	if len(albums) != 1 || albums[0].ID != "000MkMni19LlIA" {
		t.Fatalf("albums=%v", albums)
	}
}

func TestQQClientSearchOldFields(t *testing.T) {
	body := []byte(`{"data":{"song":{"list":[
		{"songmid":"abcMID","songname":"七里香","interval":180,
		 "singer":[{"name":"周杰伦"}],"albumname":"七里香","albummid":"album1",
		 "pay":{"payplay":1}}
	]}}}`)
	songs := songsFromClientSearch(body)
	if len(songs) != 1 || songs[0].ID != "abcMID" || songs[0].Name != "七里香" {
		t.Fatalf("songs=%v", songs)
	}
}

func TestQQPlaylistsAndAlbums(t *testing.T) {
	lists := playlistsFromClientSearch([]byte(`{"data":{"list":[
		{"dissid":123,"dissname":"周杰伦精选","imgurl":"http://img.qq.com/a.jpg","song_count":40,"creator":{"name":"官方"}}
	]}}`))
	if len(lists) != 1 || lists[0].ID != "123" || lists[0].Name != "周杰伦精选" {
		t.Fatalf("lists=%v", lists)
	}
	if lists[0].Cover != "https://img.qq.com/a.jpg" {
		t.Fatalf("cover=%s", lists[0].Cover)
	}
	albums := albumsFromMusicu([]byte(`{"req":{"data":{"body":{"album":{"list":[
		{"albumMID":"000MkMni19LlIA","albumName":"叶惠美","singerName":"周杰伦"}
	]}}}}}`))
	if len(albums) != 1 || albums[0].ID != "000MkMni19LlIA" {
		t.Fatalf("albums=%v", albums)
	}
}

func TestLiveQQSearchProbes(t *testing.T) {
	if os.Getenv("QQ_LIVE") == "" {
		t.Skip("set QQ_LIVE=1 to hit y.qq.com")
	}
	probes := []string{
		"https://c.y.qq.com/splcloud/fcgi-bin/smartbox_new.fcg?is_xml=0&format=json&key=%E5%91%A8%E6%9D%B0%E4%BC%A6&g_tk=5381&loginUin=0&hostUin=0&inCharset=utf8&outCharset=utf-8&platform=yqq.json&needNewCode=0",
		"http://c.y.qq.com/soso/fcgi-bin/search_for_qq_cp?w=%E5%91%A8%E6%9D%B0%E4%BC%A6&format=json&p=1&n=10",
		"https://c.y.qq.com/soso/fcgi-bin/client_search_cp?ct=24&qqmusic_ver=1298&new_json=1&remoteplace=txt.yqq.song&t=0&aggr=1&cr=1&catZhida=1&p=1&n=20&w=%E5%91%A8%E6%9D%B0%E4%BC%A6&g_tk=5381&loginUin=0&hostUin=0&format=json&inCharset=utf8&outCharset=utf-8&platform=yqq.json&needNewCode=0",
	}
	for _, u := range probes {
		body, err := qqGet(u, "", "https://y.qq.com/")
		if err != nil {
			t.Logf("ERR %s %v", u, err)
			continue
		}
		t.Logf("OK %d %s", len(body), clipQQ(body, 220))
	}
}

func TestLiveQQSearchJayChou(t *testing.T) {
	if os.Getenv("QQ_LIVE") == "" {
		t.Skip("set QQ_LIVE=1 to hit y.qq.com")
	}
	songs, err := searchQQSongs("", "周杰伦", 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(songs) == 0 {
		t.Fatal("qq song search for 周杰伦 returned nothing")
	}
	t.Logf("songs=%d first=%s %s vip=%v", len(songs), songs[0].Name, songs[0].Artist, songs[0].IsVIP)
	lists, err := searchQQPlaylists("", "周杰伦", 1, 50)
	if err != nil {
		t.Logf("playlists err=%v", err)
	} else {
		t.Logf("playlists=%d first=%s", len(lists), lists[0].Name)
	}
	albums, err := searchQQAlbums("", "周杰伦", 1, 50)
	if err != nil {
		t.Logf("albums err=%v", err)
	} else {
		t.Logf("albums=%d first=%s", len(albums), albums[0].Name)
	}
}

func clipQQ(b []byte, n int) string {
	s := string(b)
	if len(s) > n {
		return s[:n]
	}
	return s
}
