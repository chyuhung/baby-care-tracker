package handlers

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// 回归：备注里的 emoji 曾让导出 500。
// 成因是 go-pdf/fpdf v0.9.0 的 SplitText 按 rune 索引宽度表 Cw（只覆盖 BMP，
// 长度 65536）且不做长度检查，emoji（如 🍼 U+1F37C = 127868）必然越界 panic，
// 被 gin.Recovery 兜住后前端只看到「导出失败」。
func TestPDFSafe(t *testing.T) {
	cases := []struct{ in, want string }{
		{"一切正常", "一切正常"},
		{"🍼吃奶", "?吃奶"},
		{"😊😊", "??"},
		{"第一行\n第二行", "第一行\n第二行"}, // \n 必须保留：SplitText 靠它断行
		{"a\tb", "a\tb"},
		{"a\x00b\x01c", "abc"}, // 控制字符丢弃
		{"", ""},
		// 组合符与零宽字符在 BMP 内，字体缺字形但不会越界，保持原样
		{"e\u0301", "e\u0301"},
	}
	for _, c := range cases {
		if got := pdfSafe(c.in); got != c.want {
			t.Errorf("pdfSafe(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestBuildPDF_EmojiInNote(t *testing.T) {
	loc := time.FixedZone("user", 8*60)
	now := time.Now().In(loc)
	d := &reportData{
		BabyName:  "龙宝🍼",
		Gender:    "male",
		Owner:     "mama😊",
		TzOffset:  8 * 60,
		Generated: now,
		Feeding: []feedingRow{
			{T: now, Type: "bottle", Amt: 120, Dur: 15, Brand: "爱他美🍼", Note: "吃得香😊"},
		},
		Diaper:     []diaperRow{{T: now, Type: "mixed", Note: "正常👍"}},
		Sleep:      []spanRow{{Start: now.Add(-time.Hour), End: now, Note: "睡得好😴"}},
		Temp:       []tempRow{{T: now, Val: 36.8, Loc: "腋下", Note: "无🌡"}},
		Outdoor:    []spanRow{{Start: now.Add(-2 * time.Hour), End: now, Note: "公园🌳"}},
		Supplement: []suppRow{{T: now, Name: "维生素D💊", Val: 400, Unit: "IU", Note: "每天"}},
		Growth:     []growthRow{{T: now, H: 60, W: 6.1, Hd: 40, Note: "长得好📈"}},
	}
	out, err := buildPDF(d)
	if err != nil {
		t.Fatalf("含 emoji 的报表生成失败: %v", err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF")) {
		t.Fatal("输出不是 PDF")
	}
	// 清洗是就地改 d，据此确认每个入口都过了 pdfSafe
	for name, got := range map[string]string{
		"宝宝名": d.BabyName, "导出人": d.Owner,
		"喂奶备注": d.Feeding[0].Note, "品牌": d.Feeding[0].Brand,
		"补剂名": d.Supplement[0].Name, "户外备注": d.Outdoor[0].Note,
	} {
		if strings.ContainsAny(got, "🍼😊👍🌳💊") {
			t.Errorf("%s 仍含非 BMP 字符: %q", name, got)
		}
	}
}

// 极端串：控制字符 + 超长 + 换行混排，确认不会 panic 且能分页。
func TestBuildPDF_PathologicalText(t *testing.T) {
	loc := time.FixedZone("user", 8*60)
	now := time.Now().In(loc)
	long := strings.Repeat("很长的备注内容，", 300)
	d := &reportData{
		BabyName: "宝", Gender: "female", TzOffset: 8 * 60, Generated: now,
		Feeding: []feedingRow{
			{T: now, Type: "bottle", Amt: 100, Note: long},
			{T: now.Add(-time.Hour), Type: "breast", Side: "left", Note: "a\x00b\x1bc" + strings.Repeat("x", 500)},
		},
	}
	if _, err := buildPDF(d); err != nil {
		t.Fatalf("极端文本生成失败: %v", err)
	}
}
