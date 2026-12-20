package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Credentials stay on the authenticated transport, including on redirects.
func (c *Client) Download(ctx context.Context, kind, name string, dst io.Writer) error {
	urlPath := c.base + "/downloads/" + url.PathEscape(kind) + "/" + url.PathEscape(name)
	req, err := http.NewRequestWithContext(ctx, "GET", urlPath, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-LinkRadar-Generation", c.generation)
	req.Header.Set("Accept-Encoding", "identity")
	h := &http.Client{Timeout: 10 * time.Minute, Transport: c.http.Transport, CheckRedirect: c.http.CheckRedirect}
	res, err := h.Do(req)
	if err != nil {
		return errors.New("无法连接到备份服务")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/octet-stream" || res.ContentLength < 0 {
		return errors.New("文件不存在、无权限或服务端不支持导出")
	}
	n, err := io.Copy(dst, res.Body)
	if err != nil || n != res.ContentLength {
		return errors.New("下载未完成，请重试")
	}
	return nil
}
