package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"wx_channel/pkg/clawreq"
)

func main() {
	rawURL := flag.String("url", "https://mp.weixin.qq.com/s/MP5z-EDp-ITvgWpHxGwFPg", "wxmp article URL")
	profile := flag.String("profile", string(clawreq.ProfileChrome), "fingerprint profile: chrome, firefox, safari, safari-ios, random")
	timeout := flag.Duration("timeout", 30*time.Second, "request timeout")
	out := flag.String("out", "wxmp_article.html", "path to save decoded HTML")
	flag.Parse()

	client, err := clawreq.New(clawreq.Config{
		Profile:         clawreq.Profile(strings.TrimSpace(*profile)),
		Timeout:         *timeout,
		FollowRedirects: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer client.CloseIdleConnections()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	resp, err := client.Get(ctx, *rawURL,
		clawreq.WithReferer("https://mp.weixin.qq.com/"),
	)
	if err != nil {
		log.Fatal(err)
	}
	text, err := resp.Text()
	if err != nil {
		log.Fatal(err)
	}

	blocked := containsAny(strings.ToLower(text), []string{
		"just a moment",
		"checking your browser",
		"cf-chl",
		"cf-ray",
		"cloudflare",
		"verify you are human",
		"attention required",
		"请输入验证码",
		"环境异常",
		"访问受限",
	})

	fmt.Println("url:", *rawURL)
	fmt.Println("profile:", *profile)
	fmt.Println("status:", resp.Status)
	fmt.Println("final_url:", resp.FinalURL)
	fmt.Println("content_type:", resp.ContentType())
	fmt.Println("bytes:", len(resp.Body))
	fmt.Println("decoded_chars:", len([]rune(text)))
	fmt.Println("blocked:", blocked)

	if title := between(text, "<title>", "</title>"); title != "" {
		fmt.Println("title:", strings.TrimSpace(title))
	}

	hasArticle := strings.Contains(text, "rich_media_content") || strings.Contains(text, "js_content")
	fmt.Println("has_article_content:", hasArticle)

	redirectedToLogin := strings.Contains(resp.FinalURL, "open.weixin.qq.com") || strings.Contains(resp.FinalURL, "login")
	fmt.Println("redirected_to_login:", redirectedToLogin)

	if *out != "" {
		if err := os.WriteFile(*out, []byte(text), 0644); err != nil {
			log.Fatal(err)
		}
		fmt.Println("saved:", *out)
	}

	if blocked || redirectedToLogin {
		fmt.Println("\nFAILED: 文章下载被风控拦截或需要登录")
		os.Exit(1)
	}

	if !hasArticle {
		fmt.Println("\nWARNING: 未检测到文章内容标记，可能下载失败")
		os.Exit(1)
	}

	fmt.Println("\nSUCCESS: 文章下载成功，未被风控")
}

func containsAny(text string, values []string) bool {
	for _, value := range values {
		if strings.Contains(text, value) {
			return true
		}
	}
	return false
}

func between(text string, start string, end string) string {
	idx := strings.Index(text, start)
	if idx < 0 {
		return ""
	}
	idx += len(start)
	rest := text[idx:]
	endIdx := strings.Index(rest, end)
	if endIdx < 0 {
		return ""
	}
	return rest[:endIdx]
}
