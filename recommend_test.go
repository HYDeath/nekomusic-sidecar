package main

import (
	"testing"

	"github.com/guohuiyuan/music-lib/model"
)

func TestRecommendCoverLimitSkipsBilibili(t *testing.T) {
	if recommendCoverLimit("bilibili") != 0 {
		t.Fatalf("bilibili should not wait on cover backfill")
	}
	if recommendCoverLimit("netease") != 24 {
		t.Fatalf("netease still backfills covers")
	}
}

func TestBilibiliRecommendRetriesKeywords(t *testing.T) {
	got := recommendKeywords("bilibili")
	if len(got) < 3 || got[0] != "热门" {
		t.Fatalf("keywords=%v", got)
	}
	calls := 0
	lists, err := searchRecommendPlaylists("bilibili", func(q string) ([]model.Playlist, error) {
		calls++
		if q == "热门" {
			return nil, errRecommendEmpty
		}
		if q == "音乐" {
			return []model.Playlist{{ID: "1", Name: "hit"}}, nil
		}
		t.Fatalf("unexpected keyword %q", q)
		return nil, nil
	})
	if err != nil || len(lists) != 1 || calls != 2 {
		t.Fatalf("lists=%d err=%v calls=%d", len(lists), err, calls)
	}
}

var errRecommendEmpty = errString("empty")

type errString string

func (e errString) Error() string { return string(e) }

func TestOfficialChartsHaveCovers(t *testing.T) {
	charts := officialNeteaseCharts()
	if len(charts) != 3 {
		t.Fatalf("charts=%d", len(charts))
	}
	for _, pl := range charts {
		if pl.Cover == "" {
			t.Fatalf("%s missing cover", pl.Name)
		}
		if officialChartCover(pl.ID) == "" {
			t.Fatalf("%s cover helper empty", pl.ID)
		}
	}
}

func TestUsableBiliSongKeepsCoverWithoutName(t *testing.T) {
	if usableBiliSong(nil) {
		t.Fatal("nil song")
	}
	song := keepBiliSong(&model.Song{Cover: "https://i0.hdslb.com/cover.jpg", Duration: 215}, "BV1xx|1")
	if !usableBiliSong(song) {
		t.Fatal("cover+duration should be usable")
	}
	if song.Source != "bilibili" {
		t.Fatalf("source=%q", song.Source)
	}
	if song.ID != "BV1xx|1" {
		t.Fatalf("id=%q", song.ID)
	}
}
