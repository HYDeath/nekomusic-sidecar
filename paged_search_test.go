package main

import "testing"

func TestInferSearchTotalKeepsFullPageOpen(t *testing.T) {
	if got := inferSearchTotal(0, 24, 24, 24); got <= 24 {
		t.Fatalf("full page without catalog total must bump: %d", got)
	}
	if got := inferSearchTotal(0, 10, 24, 10); got <= 10 {
		t.Fatalf("music-lib 10-cap must bump: %d", got)
	}
	if got := inferSearchTotal(0, 24, 24, 680); got != 680 {
		t.Fatalf("reported total=%d", got)
	}
}

func TestParseKugouSearchReadsTotalAndPage(t *testing.T) {
	body := []byte(`{"data":{"total":888,"lists":[
		{"FileHash":"abc","SongName":"<em>DJ</em>","SingerName":"Mikis","AlbumName":"Mix","Duration":180,"Image":"http://img/{size}/x.jpg"}
	]}}`)
	page, err := parseKugouSearch(body, 2, 24)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 888 {
		t.Fatalf("total=%d", page.Total)
	}
	if len(page.Songs) != 1 || page.Songs[0].ID != "abc" || page.Songs[0].Name != "DJ" {
		t.Fatalf("song=%+v", page.Songs)
	}
	if page.Songs[0].Cover != "http://img/240/x.jpg" {
		t.Fatalf("cover=%s", page.Songs[0].Cover)
	}
}

func TestParseKuwoSearchReadsTotal(t *testing.T) {
	body := []byte(`{"TOTAL":"512","abslist":[
		{"MUSICRID":"MUSIC_99","SONGNAME":"DJ","ARTIST":"A","ALBUM":"B","DURATION":"90"}
	]}`)
	page, err := parseKuwoSearch(body, 1, 24)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 512 || page.Songs[0].ID != "99" {
		t.Fatalf("page=%+v", page)
	}
}

func TestParseBilibiliSearchSkipsViewFetch(t *testing.T) {
	body := []byte(`{"data":{"numResults":1200,"result":[
		{"bvid":"BV1xx","title":"<em class=\"keyword\">DJ</em> live","author":"UP","pic":"//i0.hdslb.com/x.jpg","duration":"3:21"}
	]}}`)
	page, err := parseBilibiliSearch(body, 1, 24)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1200 {
		t.Fatalf("total=%d", page.Total)
	}
	if page.Songs[0].ID != "BV1xx" || page.Songs[0].Name != "DJ live" || page.Songs[0].Duration != 201 {
		t.Fatalf("song=%+v", page.Songs[0])
	}
	if page.Songs[0].Cover != "https://i0.hdslb.com/x.jpg" {
		t.Fatalf("cover=%s", page.Songs[0].Cover)
	}
}

func TestParseMiguSearchReadsTotalCount(t *testing.T) {
	body := []byte(`{"songResultData":{"totalCount":"333","result":[
		{"contentId":"6001","name":"DJ","singers":[{"name":"A"}],"albums":[{"name":"B"}],
		 "rateFormats":[{"resourceType":"2","formatType":"HQ"}]}
	]}}`)
	page, err := parseMiguSearch(body, 1, 24)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 333 || page.Songs[0].ID != "6001|2|HQ" {
		t.Fatalf("page=%+v", page)
	}
}

func TestQQJSONIntReadsSongTotal(t *testing.T) {
	body := []byte(`{"data":{"song":{"totalnum":1500,"list":[]}}}`)
	if got := qqJSONInt(body, "data", "song", "totalnum"); got != 1500 {
		t.Fatalf("total=%d", got)
	}
}
