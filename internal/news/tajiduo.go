// SPDX-License-Identifier: GPL-3.0-or-later

package news

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// TajiduoAPIOrigin is the public read-only web API host of Perfect World's
	// official Tajiduo community (requires no login or credentials).
	TajiduoAPIOrigin = "https://bbs-api.tajiduo.com"
	// TajiduoWebOrigin is the public web host of the official Tajiduo community.
	TajiduoWebOrigin = "https://www.tajiduo.com"

	// tajiduoOfficialColumnID is the official 《异环》 news column ("官方资讯")
	// under communityId=2.
	tajiduoOfficialColumnID = "4"
	tajiduoListCount        = "10"
	maxTajiduoFeed          = 512 << 10
	tajiduoMinGapCap        = 250 * time.Millisecond
)

var (
	tajiduoCST      = time.FixedZone("CST", 8*3600)
	blockEndPattern = regexp.MustCompile(`(?i)</(?:p|div|li|h[1-6])\s*>`)
	tajiduoDigitsRe = regexp.MustCompile(`^[0-9]{1,20}$`)
)

// tajiduoCategoryMap maps the three official Tajiduo columnId=4 officialType
// buckets onto the launcher's three announcement board tabs.
var tajiduoCategoryMap = [3]struct {
	category     Category
	officialType string
}{
	{Announcements, "3"}, // 公告（维护、版本更新、卡池/活动规则公告）
	{Events, "2"},        // 活动（有奖活动、社区与版本活动）
	{News, "1"},          // 资讯（角色档案、前瞻情报、PV 与研发资讯）
}

type tajiduoPostSummary struct {
	PostID     int64  `json:"postId"`
	Subject    string `json:"subject"`
	CreateTime int64  `json:"createTime"`
}

type tajiduoPostListResp struct {
	Code int `json:"code"`
	Data struct {
		Posts []tajiduoPostSummary `json:"posts"`
	} `json:"data"`
}

type tajiduoColumnHomeResp struct {
	Code int `json:"code"`
	Data struct {
		Anns []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			WebPath string `json:"webPath"`
		} `json:"anns"`
	} `json:"data"`
}

type tajiduoPostFullResp struct {
	Code int `json:"code"`
	Data struct {
		Post struct {
			PostID     int64  `json:"postId"`
			Subject    string `json:"subject"`
			CreateTime int64  `json:"createTime"`
			Content    string `json:"content"`
		} `json:"post"`
	} `json:"data"`
}

func (c *Client) tajiduoAPIOrigin() string {
	return strings.TrimRight(strings.TrimSpace(c.TajiduoBase), "/")
}

func (c *Client) tajiduoWebOrigin() string {
	base := strings.TrimRight(strings.TrimSpace(c.TajiduoWebBase), "/")
	if base == "" {
		return TajiduoWebOrigin
	}
	return base
}

func (c *Client) tajiduoFeed(ctx context.Context) (Feed, error) {
	apiBase := c.tajiduoAPIOrigin()
	if apiBase == "" {
		return Feed{}, fmt.Errorf("%w: tajiduo source disabled", ErrFeedFormat)
	}
	webBase := c.tajiduoWebOrigin()

	var (
		items     []Item
		seenURL   = make(map[string]bool)
		succeeded int
		firstErr  error
	)
	for _, bucket := range tajiduoCategoryMap {
		endpoint := apiBase + "/bbs/wapi/getOfficialPostList?columnId=" + tajiduoOfficialColumnID +
			"&officialType=" + bucket.officialType +
			"&count=" + tajiduoListCount + "&sortType=1&version=0"
		body, err := c.getTajiduoJSON(ctx, endpoint, maxTajiduoFeed)
		if err != nil {
			if ctx.Err() != nil {
				return Feed{}, ctx.Err()
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		parsed, err := parseTajiduoPostList(body, bucket.category, webBase, c.Hosts)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		succeeded++
		for _, item := range parsed {
			if seenURL[item.URL] {
				continue
			}
			seenURL[item.URL] = true
			items = append(items, item)
		}
	}
	if ctx.Err() != nil {
		return Feed{}, ctx.Err()
	}
	if succeeded == 0 {
		if firstErr == nil {
			firstErr = ErrEntryShape
		}
		return Feed{}, firstErr
	}
	if len(items) == 0 {
		return Feed{}, ErrEntryShape
	}
	sortItems(items)

	feed := Feed{
		Items:  items,
		Source: SourceTajiduo,
	}
	banners, bannerErr := c.tajiduoBanners(ctx, apiBase, webBase)
	if ctx.Err() != nil {
		return Feed{}, ctx.Err()
	}
	if bannerErr == nil && len(banners) > 0 {
		feed.Banners = banners
	} else if fallbackBanners, err := c.Banners(ctx); err == nil && len(fallbackBanners) > 0 {
		feed.Banners = fallbackBanners
	} else if ctx.Err() != nil {
		return Feed{}, ctx.Err()
	}
	return feed, nil
}

func (c *Client) tajiduoBanners(ctx context.Context, apiBase, webBase string) ([]Banner, error) {
	endpoint := apiBase + "/apihub/wapi/getColumnHome?columnId=" + tajiduoOfficialColumnID
	body, err := c.getTajiduoJSON(ctx, endpoint, maxBannerScript)
	if err != nil {
		return nil, err
	}
	var resp tajiduoColumnHomeResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBannerScript, err)
	}
	if resp.Code != 0 {
		return nil, fmt.Errorf("%w: tajiduo status code %d", ErrBannerScript, resp.Code)
	}
	linkBase := webBase + "/bbs/"
	var banners []Banner
	for _, ann := range resp.Data.Anns {
		title := strings.Join(strings.Fields(ann.Title), " ")
		if title == "" {
			continue
		}
		link, ok := officialPageURL(ann.WebPath, linkBase, c.Hosts)
		if !ok {
			continue
		}
		img, ok := officialImageURL(ann.URL, c.ImageHosts)
		if !ok {
			continue
		}
		banners = append(banners, Banner{
			Title:    title,
			URL:      link,
			ImageURL: img,
		})
	}
	return banners, nil
}

func (c *Client) tajiduoDetail(ctx context.Context, rawURL, postID string) (Detail, error) {
	apiBase := c.tajiduoAPIOrigin()
	if apiBase == "" {
		return Detail{}, ErrArticleText
	}
	endpoint := apiBase + "/bbs/wapi/getPostFull?postId=" + postID
	body, err := c.getTajiduoJSON(ctx, endpoint, maxArticle)
	if err != nil {
		return Detail{}, err
	}
	return parseTajiduoPost(body, rawURL)
}

func (c *Client) getTajiduoJSON(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	current := rawURL
	gap := c.MinGap
	if gap > tajiduoMinGapCap {
		gap = tajiduoMinGapCap
	}
	for hop := 0; hop <= maxRedirects; hop++ {
		if err := allowedBy(current, c.DataHosts); err != nil {
			return nil, err
		}
		if err := c.pauseGap(ctx, gap); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current, nil)
		if err != nil {
			return nil, fmt.Errorf("news: %w", err)
		}
		req.Header.Set("User-Agent", "oddward-launcher (read-only announcement reader)")
		req.Header.Set("Accept", "application/json")
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, fmt.Errorf("news: %w", err)
		}
		body, readErr := readBounded(resp.Body, limit)
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		switch {
		case resp.StatusCode == http.StatusOK:
			return body, nil
		case resp.StatusCode >= 300 && resp.StatusCode < 400:
			location := resp.Header.Get("Location")
			if location == "" {
				return nil, fmt.Errorf("news: %s: status %d without a location", current, resp.StatusCode)
			}
			next, err := resolveURL(current, location)
			if err != nil {
				return nil, err
			}
			current = next
		default:
			return nil, fmt.Errorf("news: %s: status %d", current, resp.StatusCode)
		}
	}
	return nil, fmt.Errorf("news: %s: too many redirects", rawURL)
}

func parseTajiduoPostList(data []byte, category Category, webBase string, hosts []string) ([]Item, error) {
	var resp tajiduoPostListResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFeedFormat, err)
	}
	if resp.Code != 0 {
		return nil, fmt.Errorf("%w: tajiduo code %d", ErrFeedFormat, resp.Code)
	}
	var items []Item
	for _, p := range resp.Data.Posts {
		title := strings.Join(strings.Fields(p.Subject), " ")
		if title == "" || p.PostID <= 0 {
			continue
		}
		rawURL := webBase + "/bbs/post?postId=" + strconv.FormatInt(p.PostID, 10)
		if _, ok := tajiduoPostID(rawURL, hosts); !ok {
			continue
		}
		var date time.Time
		if p.CreateTime > 0 {
			local := time.UnixMilli(p.CreateTime).In(tajiduoCST)
			date = time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
		}
		items = append(items, Item{
			Title:    title,
			URL:      rawURL,
			Date:     date,
			Category: category,
			Channel:  category.Channel(),
		})
	}
	return items, nil
}

func parseTajiduoPost(data []byte, rawURL string) (Detail, error) {
	var resp tajiduoPostFullResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return Detail{}, fmt.Errorf("%w: %v", ErrArticleText, err)
	}
	if resp.Code != 0 || resp.Data.Post.PostID <= 0 {
		return Detail{}, ErrArticleText
	}
	post := resp.Data.Post
	detail := Detail{
		Title: strings.Join(strings.Fields(post.Subject), " "),
		URL:   rawURL,
	}
	if post.CreateTime > 0 {
		detail.Date = time.UnixMilli(post.CreateTime).In(tajiduoCST).Format("2006.01.02")
	}
	block := post.Content
	block = scriptPattern.ReplaceAllString(block, "")
	block = stylePattern.ReplaceAllString(block, "")
	block = breakPattern.ReplaceAllString(block, " ")
	block = blockEndPattern.ReplaceAllString(block, paragraphMark)
	for _, chunk := range strings.Split(block, paragraphMark) {
		if paragraph := cleanText(chunk); paragraph != "" {
			detail.Paragraphs = append(detail.Paragraphs, paragraph)
		}
	}
	if len(detail.Paragraphs) == 0 {
		if detail.Title == "" {
			return Detail{}, ErrArticleText
		}
		detail.Paragraphs = []string{detail.Title}
	}
	if detail.Title == "" {
		detail.Title = detail.Paragraphs[0]
	}
	return detail, nil
}

// tajiduoPostID validates that rawURL is an official HTTPS Tajiduo post link
// (`/bbs/post?postId=<digits>`) on an allowlisted host and returns the post ID.
func tajiduoPostID(rawURL string, hosts []string) (string, bool) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", false
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	if !hostAllowed(parsed.Host, hosts) {
		return "", false
	}
	if parsed.Path != "/bbs/post" {
		return "", false
	}
	q := parsed.Query()
	if len(q) != 1 {
		return "", false
	}
	id := q.Get("postId")
	if !tajiduoDigitsRe.MatchString(id) {
		return "", false
	}
	return id, true
}
