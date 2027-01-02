package dns

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultTTL = 300

func httpClientOrDefault(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func baseURLOrDefault(cfg map[string]string, def string) string {
	if v := strings.TrimRight(strings.TrimSpace(cfg["apiBaseUrl"]), "/"); v != "" {
		return v
	}
	return def
}

// NewAdapter constructs the appropriate DNS provider adapter for providerType.
func NewAdapter(providerType string, creds, cfg map[string]string, client *http.Client) (Adapter, error) {
	c := httpClientOrDefault(client)
	switch ProviderType(strings.ToLower(strings.TrimSpace(providerType))) {
	case ProviderCloudflare:
		tok := strings.TrimSpace(creds["apiToken"])
		if tok == "" {
			return nil, errors.New("cloudflare requires apiToken")
		}
		return &cloudflareAdapter{token: tok, baseURL: baseURLOrDefault(cfg, "https://api.cloudflare.com/client/v4"), client: c}, nil
	case ProviderHetzner:
		tok := strings.TrimSpace(creds["apiToken"])
		if tok == "" {
			return nil, errors.New("hetzner requires apiToken")
		}
		return &hetznerAdapter{token: tok, baseURL: baseURLOrDefault(cfg, "https://dns.hetzner.com/api/v1"), client: c}, nil
	case ProviderDigitalOcean:
		tok := strings.TrimSpace(creds["apiToken"])
		if tok == "" {
			return nil, errors.New("digitalocean requires apiToken")
		}
		return &digitalOceanAdapter{token: tok, baseURL: baseURLOrDefault(cfg, "https://api.digitalocean.com/v2"), client: c}, nil
	case ProviderPorkbun:
		ak := strings.TrimSpace(creds["apiKey"])
		sk := strings.TrimSpace(creds["secretApiKey"])
		if ak == "" || sk == "" {
			return nil, errors.New("porkbun requires apiKey and secretApiKey")
		}
		return &porkbunAdapter{apiKey: ak, secretKey: sk, baseURL: baseURLOrDefault(cfg, "https://api.porkbun.com/api/json/v3"), client: c}, nil
	case ProviderRoute53:
		ak := strings.TrimSpace(creds["accessKeyId"])
		sk := strings.TrimSpace(creds["secretAccessKey"])
		if ak == "" || sk == "" {
			return nil, errors.New("route53 requires accessKeyId and secretAccessKey")
		}
		region := strings.TrimSpace(cfg["region"])
		if region == "" {
			region = "us-east-1"
		}
		return &route53Adapter{accessKey: ak, secretKey: sk, region: region, baseURL: baseURLOrDefault(cfg, "https://route53.amazonaws.com"), client: c}, nil
	case ProviderWebhook:
		rawURL := strings.TrimSpace(cfg["url"])
		if rawURL == "" {
			rawURL = strings.TrimSpace(creds["url"])
		}
		if err := validateWebhookURL(rawURL); err != nil {
			return nil, err
		}
		return &webhookAdapter{
			url:           rawURL,
			authHeader:    strings.TrimSpace(cfg["authHeader"]),
			authToken:     strings.TrimSpace(creds["authToken"]),
			signingSecret: strings.TrimSpace(creds["signingSecret"]),
			client:        c,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported DNS provider type %q", providerType)
	}
}

func validateWebhookURL(raw string) error {
	if raw == "" {
		return errors.New("webhook DNS provider requires url")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("webhook url must be a valid http:// or https:// URL")
	}
	return nil
}

func doJSON(ctx context.Context, client *http.Client, method, targetURL string, headers map[string]string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 240 {
			msg = msg[:240]
		}
		return fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, msg)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func relativeRecordName(fqdn, zoneName string) string {
	f := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(fqdn)), ".")
	z := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(zoneName)), ".")
	if f == z {
		return "@"
	}
	suffix := "." + z
	if strings.HasSuffix(f, suffix) {
		return strings.TrimSuffix(f, suffix)
	}
	return f
}

// ── Cloudflare ──────────────────────────────────────────────────────────────

type cloudflareAdapter struct {
	token   string
	baseURL string
	client  *http.Client
}

func (a *cloudflareAdapter) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + a.token}
}

func (a *cloudflareAdapter) Validate(ctx context.Context) error {
	var res struct {
		Success bool `json:"success"`
	}
	if err := doJSON(ctx, a.client, http.MethodGet, a.baseURL+"/user/tokens/verify", a.headers(), nil, &res); err != nil {
		return err
	}
	if !res.Success {
		return errors.New("cloudflare token verification failed")
	}
	return nil
}

func (a *cloudflareAdapter) ListZones(ctx context.Context) ([]Zone, error) {
	var res struct {
		Success bool `json:"success"`
		Result  []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"result"`
	}
	if err := doJSON(ctx, a.client, http.MethodGet, a.baseURL+"/zones?per_page=50", a.headers(), nil, &res); err != nil {
		return nil, err
	}
	zones := make([]Zone, 0, len(res.Result))
	for _, z := range res.Result {
		zones = append(zones, Zone{ID: z.ID, Name: z.Name})
	}
	return zones, nil
}

func (a *cloudflareAdapter) UpsertRecord(ctx context.Context, zone Zone, rec Record) (string, error) {
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = 1 // auto
	}
	var existing struct {
		Result []struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	q := url.Values{}
	q.Set("type", rec.Type)
	q.Set("name", rec.Name)
	_ = doJSON(ctx, a.client, http.MethodGet, fmt.Sprintf("%s/zones/%s/dns_records?%s", a.baseURL, zone.ID, q.Encode()), a.headers(), nil, &existing)

	payload := map[string]any{
		"type":    rec.Type,
		"name":    rec.Name,
		"content": rec.Content,
		"ttl":     ttl,
		"proxied": rec.Proxied,
	}
	var res struct {
		Success bool `json:"success"`
		Result  struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	if len(existing.Result) > 0 && existing.Result[0].ID != "" {
		id := existing.Result[0].ID
		if err := doJSON(ctx, a.client, http.MethodPut, fmt.Sprintf("%s/zones/%s/dns_records/%s", a.baseURL, zone.ID, id), a.headers(), payload, &res); err != nil {
			return "", err
		}
		if res.Result.ID != "" {
			return res.Result.ID, nil
		}
		return id, nil
	}
	if err := doJSON(ctx, a.client, http.MethodPost, fmt.Sprintf("%s/zones/%s/dns_records", a.baseURL, zone.ID), a.headers(), payload, &res); err != nil {
		return "", err
	}
	return res.Result.ID, nil
}

func (a *cloudflareAdapter) DeleteRecord(ctx context.Context, zone Zone, recordID string) error {
	return doJSON(ctx, a.client, http.MethodDelete, fmt.Sprintf("%s/zones/%s/dns_records/%s", a.baseURL, zone.ID, recordID), a.headers(), nil, nil)
}

// ── Hetzner DNS ─────────────────────────────────────────────────────────────

type hetznerAdapter struct {
	token   string
	baseURL string
	client  *http.Client
}

func (a *hetznerAdapter) headers() map[string]string {
	return map[string]string{"Auth-API-Token": a.token}
}

func (a *hetznerAdapter) Validate(ctx context.Context) error {
	_, err := a.ListZones(ctx)
	return err
}

func (a *hetznerAdapter) ListZones(ctx context.Context) ([]Zone, error) {
	var res struct {
		Zones []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"zones"`
	}
	if err := doJSON(ctx, a.client, http.MethodGet, a.baseURL+"/zones", a.headers(), nil, &res); err != nil {
		return nil, err
	}
	out := make([]Zone, 0, len(res.Zones))
	for _, z := range res.Zones {
		out = append(out, Zone{ID: z.ID, Name: z.Name})
	}
	return out, nil
}

func (a *hetznerAdapter) UpsertRecord(ctx context.Context, zone Zone, rec Record) (string, error) {
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	rel := relativeRecordName(rec.Name, zone.Name)
	var existing struct {
		Records []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"records"`
	}
	_ = doJSON(ctx, a.client, http.MethodGet, fmt.Sprintf("%s/records?zone_id=%s", a.baseURL, url.QueryEscape(zone.ID)), a.headers(), nil, &existing)
	var matchID string
	for _, r := range existing.Records {
		if strings.EqualFold(r.Name, rel) && strings.EqualFold(r.Type, rec.Type) {
			matchID = r.ID
			break
		}
	}
	payload := map[string]any{
		"zone_id": zone.ID,
		"type":    rec.Type,
		"name":    rel,
		"value":   rec.Content,
		"ttl":     ttl,
	}
	var res struct {
		Record struct {
			ID string `json:"id"`
		} `json:"record"`
	}
	if matchID != "" {
		if err := doJSON(ctx, a.client, http.MethodPut, fmt.Sprintf("%s/records/%s", a.baseURL, matchID), a.headers(), payload, &res); err != nil {
			return "", err
		}
		if res.Record.ID != "" {
			return res.Record.ID, nil
		}
		return matchID, nil
	}
	if err := doJSON(ctx, a.client, http.MethodPost, a.baseURL+"/records", a.headers(), payload, &res); err != nil {
		return "", err
	}
	return res.Record.ID, nil
}

func (a *hetznerAdapter) DeleteRecord(ctx context.Context, _ Zone, recordID string) error {
	return doJSON(ctx, a.client, http.MethodDelete, fmt.Sprintf("%s/records/%s", a.baseURL, recordID), a.headers(), nil, nil)
}

// ── DigitalOcean ────────────────────────────────────────────────────────────

type digitalOceanAdapter struct {
	token   string
	baseURL string
	client  *http.Client
}

func (a *digitalOceanAdapter) headers() map[string]string {
	return map[string]string{"Authorization": "Bearer " + a.token}
}

func (a *digitalOceanAdapter) Validate(ctx context.Context) error {
	_, err := a.ListZones(ctx)
	return err
}

func (a *digitalOceanAdapter) ListZones(ctx context.Context) ([]Zone, error) {
	var res struct {
		Domains []struct {
			Name string `json:"name"`
		} `json:"domains"`
	}
	if err := doJSON(ctx, a.client, http.MethodGet, a.baseURL+"/domains", a.headers(), nil, &res); err != nil {
		return nil, err
	}
	out := make([]Zone, 0, len(res.Domains))
	for _, d := range res.Domains {
		out = append(out, Zone{ID: d.Name, Name: d.Name})
	}
	return out, nil
}

func (a *digitalOceanAdapter) UpsertRecord(ctx context.Context, zone Zone, rec Record) (string, error) {
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	rel := relativeRecordName(rec.Name, zone.Name)
	var existing struct {
		DomainRecords []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"domain_records"`
	}
	_ = doJSON(ctx, a.client, http.MethodGet, fmt.Sprintf("%s/domains/%s/records?per_page=200", a.baseURL, url.PathEscape(zone.Name)), a.headers(), nil, &existing)
	var matchID string
	for _, r := range existing.DomainRecords {
		if strings.EqualFold(r.Name, rel) && strings.EqualFold(r.Type, rec.Type) {
			matchID = fmt.Sprintf("%d", r.ID)
			break
		}
	}
	payload := map[string]any{
		"type": rec.Type,
		"name": rel,
		"data": rec.Content,
		"ttl":  ttl,
	}
	var res struct {
		DomainRecord struct {
			ID int64 `json:"id"`
		} `json:"domain_record"`
	}
	if matchID != "" {
		if err := doJSON(ctx, a.client, http.MethodPut, fmt.Sprintf("%s/domains/%s/records/%s", a.baseURL, url.PathEscape(zone.Name), matchID), a.headers(), payload, &res); err != nil {
			return "", err
		}
		return matchID, nil
	}
	if err := doJSON(ctx, a.client, http.MethodPost, fmt.Sprintf("%s/domains/%s/records", a.baseURL, url.PathEscape(zone.Name)), a.headers(), payload, &res); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d", res.DomainRecord.ID), nil
}

func (a *digitalOceanAdapter) DeleteRecord(ctx context.Context, zone Zone, recordID string) error {
	return doJSON(ctx, a.client, http.MethodDelete, fmt.Sprintf("%s/domains/%s/records/%s", a.baseURL, url.PathEscape(zone.Name), recordID), a.headers(), nil, nil)
}

// ── Porkbun ─────────────────────────────────────────────────────────────────

type porkbunAdapter struct {
	apiKey    string
	secretKey string
	baseURL   string
	client    *http.Client
}

func (a *porkbunAdapter) authBody() map[string]any {
	return map[string]any{"apikey": a.apiKey, "secretapikey": a.secretKey}
}

func (a *porkbunAdapter) Validate(ctx context.Context) error {
	var res struct {
		Status string `json:"status"`
	}
	if err := doJSON(ctx, a.client, http.MethodPost, a.baseURL+"/ping", nil, a.authBody(), &res); err != nil {
		return err
	}
	if !strings.EqualFold(res.Status, "SUCCESS") {
		return errors.New("porkbun ping returned non-success status")
	}
	return nil
}

func (a *porkbunAdapter) ListZones(ctx context.Context) ([]Zone, error) {
	var res struct {
		Status  string `json:"status"`
		Domains []struct {
			Domain string `json:"domain"`
		} `json:"domains"`
	}
	if err := doJSON(ctx, a.client, http.MethodPost, a.baseURL+"/domain/listAll", nil, a.authBody(), &res); err != nil {
		return nil, err
	}
	out := make([]Zone, 0, len(res.Domains))
	for _, d := range res.Domains {
		out = append(out, Zone{ID: d.Domain, Name: d.Domain})
	}
	return out, nil
}

func (a *porkbunAdapter) UpsertRecord(ctx context.Context, zone Zone, rec Record) (string, error) {
	ttl := rec.TTL
	if ttl < 600 {
		ttl = 600
	}
	rel := relativeRecordName(rec.Name, zone.Name)
	sub := rel
	if sub == "@" {
		sub = ""
	}
	body := a.authBody()
	body["name"] = sub
	body["type"] = rec.Type
	body["content"] = rec.Content
	body["ttl"] = fmt.Sprintf("%d", ttl)

	var res struct {
		Status string `json:"status"`
		ID     any    `json:"id"`
	}
	endpoint := fmt.Sprintf("%s/dns/create/%s", a.baseURL, url.PathEscape(zone.Name))
	if rec.ID != "" {
		endpoint = fmt.Sprintf("%s/dns/edit/%s/%s", a.baseURL, url.PathEscape(zone.Name), url.PathEscape(rec.ID))
	}
	if err := doJSON(ctx, a.client, http.MethodPost, endpoint, nil, body, &res); err != nil {
		return "", err
	}
	if res.ID != nil {
		return fmt.Sprintf("%v", res.ID), nil
	}
	return rec.ID, nil
}

func (a *porkbunAdapter) DeleteRecord(ctx context.Context, zone Zone, recordID string) error {
	endpoint := fmt.Sprintf("%s/dns/delete/%s/%s", a.baseURL, url.PathEscape(zone.Name), url.PathEscape(recordID))
	return doJSON(ctx, a.client, http.MethodPost, endpoint, nil, a.authBody(), nil)
}

// ── AWS Route53 (stdlib SigV4 + XML) ────────────────────────────────────────

type route53Adapter struct {
	accessKey string
	secretKey string
	region    string
	baseURL   string
	client    *http.Client
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

func (a *route53Adapter) doSigned(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadSum := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(payloadSum[:])

	host := req.URL.Host
	req.Header.Set("Host", host)
	req.Header.Set("X-Amz-Date", amzDate)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/xml")
	}

	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-date:%s\n", host, amzDate)
	signedHeaders := "host;x-amz-date"
	canonicalReq := strings.Join([]string{method, req.URL.EscapedPath(), req.URL.RawQuery, canonicalHeaders, signedHeaders, payloadHash}, "\n")
	scope := fmt.Sprintf("%s/%s/route53/aws4_request", dateStamp, a.region)
	crSum := sha256.Sum256([]byte(canonicalReq))
	stringToSign := strings.Join([]string{"AWS4-HMAC-SHA256", amzDate, scope, hex.EncodeToString(crSum[:])}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+a.secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, a.region)
	kService := hmacSHA256(kRegion, "route53")
	kSigning := hmacSHA256(kService, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", a.accessKey, scope, signedHeaders, sig))

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("route53 returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func (a *route53Adapter) Validate(ctx context.Context) error {
	_, err := a.ListZones(ctx)
	return err
}

func (a *route53Adapter) ListZones(ctx context.Context) ([]Zone, error) {
	raw, err := a.doSigned(ctx, http.MethodGet, "/2013-04-01/hostedzone", nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Zones []struct {
			ID   string `xml:"Id"`
			Name string `xml:"Name"`
		} `xml:"HostedZones>HostedZone"`
	}
	if err := xml.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	out := make([]Zone, 0, len(res.Zones))
	for _, z := range res.Zones {
		id := strings.TrimPrefix(z.ID, "/hostedzone/")
		name := strings.TrimSuffix(z.Name, ".")
		out = append(out, Zone{ID: id, Name: name})
	}
	return out, nil
}

func (a *route53Adapter) changeRecord(ctx context.Context, zone Zone, action string, rec Record) error {
	ttl := rec.TTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	name := strings.TrimSuffix(rec.Name, ".") + "."
	xmlBody := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<ChangeResourceRecordSetsRequest xmlns="https://route53.amazonaws.com/doc/2013-04-01/">
  <ChangeBatch>
    <Changes>
      <Change>
        <Action>%s</Action>
        <ResourceRecordSet>
          <Name>%s</Name>
          <Type>%s</Type>
          <TTL>%d</TTL>
          <ResourceRecords>
            <ResourceRecord><Value>%s</Value></ResourceRecord>
          </ResourceRecords>
        </ResourceRecordSet>
      </Change>
    </Changes>
  </ChangeBatch>
</ChangeResourceRecordSetsRequest>`, action, name, rec.Type, ttl, rec.Content)
	_, err := a.doSigned(ctx, http.MethodPost, fmt.Sprintf("/2013-04-01/hostedzone/%s/rrset", zone.ID), []byte(xmlBody))
	return err
}

func (a *route53Adapter) UpsertRecord(ctx context.Context, zone Zone, rec Record) (string, error) {
	if err := a.changeRecord(ctx, zone, "UPSERT", rec); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s:%s:%s", rec.Type, strings.TrimSuffix(rec.Name, "."), rec.Content), nil
}

func (a *route53Adapter) DeleteRecord(ctx context.Context, zone Zone, recordID string) error {
	parts := strings.SplitN(recordID, ":", 3)
	if len(parts) != 3 {
		return errors.New("invalid route53 record identifier")
	}
	return a.changeRecord(ctx, zone, "DELETE", Record{Type: parts[0], Name: parts[1], Content: parts[2], TTL: defaultTTL})
}

// ── Custom Generic Webhook ──────────────────────────────────────────────────

type webhookAdapter struct {
	url           string
	authHeader    string
	authToken     string
	signingSecret string
	client        *http.Client
}

func (a *webhookAdapter) call(ctx context.Context, payload map[string]any, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if a.authToken != "" {
		hdr := a.authHeader
		if hdr == "" {
			hdr = "Authorization"
			req.Header.Set(hdr, "Bearer "+a.authToken)
		} else {
			req.Header.Set(hdr, a.authToken)
		}
	}
	if a.signingSecret != "" {
		m := hmac.New(sha256.New, []byte(a.signingSecret))
		m.Write(raw)
		req.Header.Set("X-GoPod-Signature-256", "sha256="+hex.EncodeToString(m.Sum(nil)))
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook DNS provider returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out != nil && len(body) > 0 {
		return json.Unmarshal(body, out)
	}
	return nil
}

func (a *webhookAdapter) Validate(ctx context.Context) error {
	return a.call(ctx, map[string]any{"action": "validate"}, nil)
}

func (a *webhookAdapter) ListZones(ctx context.Context) ([]Zone, error) {
	var res struct {
		Zones []Zone `json:"zones"`
	}
	if err := a.call(ctx, map[string]any{"action": "list_zones"}, &res); err != nil {
		return nil, err
	}
	return res.Zones, nil
}

func (a *webhookAdapter) UpsertRecord(ctx context.Context, zone Zone, rec Record) (string, error) {
	var res struct {
		RecordID string `json:"recordId"`
		ID       string `json:"id"`
	}
	if err := a.call(ctx, map[string]any{"action": "upsert", "zone": zone, "record": rec}, &res); err != nil {
		return "", err
	}
	if res.RecordID != "" {
		return res.RecordID, nil
	}
	return res.ID, nil
}

func (a *webhookAdapter) DeleteRecord(ctx context.Context, zone Zone, recordID string) error {
	return a.call(ctx, map[string]any{"action": "delete", "zone": zone, "recordId": recordID}, nil)
}
