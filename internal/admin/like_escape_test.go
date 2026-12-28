package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"rf4server/internal/config"
	"rf4server/internal/logging"
)

// 后台搜索把 % 和 _ 当通配符时，q=% 会返回全部前 N 行。
// likePattern 必须把它们按字面转义后再包上 %...%。
func TestLikePatternEscapesWildcards(t *testing.T) {
	for in, want := range map[string]string{
		"50%":      `%50\%%`,
		"bcr_5008": `%bcr\_5008%`,
		"a\\b":     `%a\\b%`,
		"plain":    `%plain%`,
		"":         `%%`,
		`_50%\_`:   `%\_50\%\\\_%`,
	} {
		if got := likePattern(in); got != want {
			t.Errorf("likePattern(%q) = %q, want %q", in, got, want)
		}
	}
}

// 商品目录搜索里的 % 和 _ 是用户输入的字面字符，不是 LIKE 通配符。
func TestCatalogItemsSearchTreatsWildcardsLiterally(t *testing.T) {
	db := testDB(t)
	// zzplain 不含 % 也不含 _；另外两个 id 含下划线，只应被 q=_ 命中。
	for _, item := range []string{"zzplain", "zzgift_full_bait", "zzworm_01"} {
		if _, err := db.SQL.Exec(`INSERT OR REPLACE INTO item_def(numeric_id,item_id,category,kind,brand,attrs_json)
			VALUES(?,?,27,'bait','','{}')`, len(item), item); err != nil {
			t.Fatalf("seed item_def %s: %v", item, err)
		}
	}
	srv := NewServer(config.Admin{JWTSecret: "like-escape-test"}, db, logging.Discard(), WebFS())
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Username:         "like-escape-tester",
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}).SignedString(srv.jwtKey)
	if err != nil {
		t.Fatal(err)
	}
	search := func(q string) []string {
		t.Helper()
		// 搜索词原样编码进 URL，裸 % 会被解析成空串。
		r := httptest.NewRequest(http.MethodGet, "/api/catalog/items?"+url.Values{"q": {q}}.Encode(), nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("q=%q 应 200, 实得 %d: %s", q, w.Code, w.Body.String())
		}
		var rows []struct {
			ItemID string `json:"item_id"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatalf("解析 q=%q 的结果: %v", q, err)
		}
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ItemID)
		}
		return ids
	}

	// 回归保护：普通搜索词仍然生效。
	if got := search("gift"); !slices.Contains(got, "zzgift_full_bait") || slices.Contains(got, "zzplain") {
		t.Fatalf("q=gift 应只命中带该词的 id, 实得 %v", got)
	}
	// 没有任何 item_id 含有字面 %，q=% 不应命中任何一行。
	if got := search("%"); len(got) != 0 {
		t.Fatalf("q=%% 把 %% 当成了通配符, 不应命中不含 %% 的 id: %v", got)
	}
	// zzplain 不含下划线，q=_ 不应命中它；带下划线的 id 仍应命中。
	if got := search("_"); slices.Contains(got, "zzplain") || !slices.Contains(got, "zzworm_01") {
		t.Fatalf("q=_ 应只命中含下划线的 id, 不应命中 zzplain: %v", got)
	}
}

func TestPlayerAndFishSearchLiteralCharacters(t *testing.T) {
	db := testDB(t)
	for i, key := range []string{"sampleXbait", "sample_bait", "sample%bait", "sample\\bait"} {
		if _, err := db.SQL.Exec(`INSERT INTO profile(uid,name,level) VALUES(?,?,1)`, 98001+i, key); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SQL.Exec(`INSERT INTO species_weight(fish_key,min_g,max_g) VALUES(?,20,1000)`, key); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SQL.Exec(`INSERT INTO loc_wiki_fish(loc,fish_key,fish_zh,in_map_roster,in_habitat)
			VALUES('lake',?,?,1,1)`, key, key); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{db: db}
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		field   string
	}{
		{"players", s.handlePlayers, "name"},
		{"fishPool", s.handleFishPool, "fish_key"},
		{"baitPrefs", s.handleBaitPrefs, "fish_key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, q := range []string{"sample_", "sample%", "sample\\"} {
				r := httptest.NewRequest(http.MethodGet, "/?q="+url.QueryEscape(q), nil)
				w := httptest.NewRecorder()
				tc.handler(w, r)
				if w.Code != http.StatusOK {
					t.Fatalf("q=%q status=%d: %s", q, w.Code, w.Body.String())
				}
				type row map[string]any
				var rows []row
				if tc.name == "baitPrefs" {
					var result struct {
						Rows []row `json:"rows"`
					}
					if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
						t.Fatal(err)
					}
					rows = result.Rows
				} else if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
					t.Fatal(err)
				}
				if len(rows) != 1 || rows[0][tc.field] != q+"bait" {
					t.Errorf("q=%q want only %q, got %v", q, q+"bait", rows)
				}
			}
		})
	}
}
