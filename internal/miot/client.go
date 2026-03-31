package miot

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	projectCode           = "mico"
	oauthClientID         = "2882303761520431603"
	oauthAuthURL          = "https://account.xiaomi.com/oauth2/authorize"
	oauthAPIHostDefault   = "mico.api.mijia.tech"
	xClientBizID          = "micoapi"
	xEncryptType          = "1"
	defaultUserAgent      = "mico/docker"
	tokenExpiresRatio     = 0.7
	defaultRequestTimeout = 30 * time.Second
	userInfoTimeout       = 30 * time.Second
	userProfileURL        = "https://open.account.xiaomi.com/user/profile"
	deviceListPageLimit   = 200
	deviceListChunkSize   = 150
	homeListLimit         = 150
	homeDeviceListLimit   = 150
)

var (
	errMissingOAuth = errors.New("oauth token missing; run auth first")
	allowedRegions  = map[string]bool{
		"cn": true,
		"de": true,
		"i2": true,
		"ru": true,
		"sg": true,
		"us": true,
	}
	publicKeyPEM = []byte("-----BEGIN PUBLIC KEY-----\n" +
		"MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAzH220YGgZOlXJ4eSleFb\n" +
		"Beylq4qHsVNzhPTUTy/caDb4a3GzqH6SX4GiYRilZZZrjjU2ckkr8GM66muaIuJw\n" +
		"r8ZB9SSY3Hqwo32tPowpyxobTN1brmqGK146X6JcFWK/QiUYVXZlcHZuMgXLlWyn\n" +
		"zTMVl2fq7wPbzZwOYFxnSRh8YEnXz6edHAqJqLEqZMP00bNFBGP+yc9xmc7ySSyw\n" +
		"OgW/muVzfD09P2iWhl3x8N+fBBWpuI5HjvyQuiX8CZg3xpEeCV8weaprxMxR0epM\n" +
		"3l7T6rJuPXR1D7yhHaEQj2+dyrZTeJO8D8SnOgzV5j4bp1dTunlzBXGYVjqDsRhZ\n" +
		"qQIDAQAB\n" +
	"-----END PUBLIC KEY-----")
)

type tokenExchangeError struct {
	StatusCode  int
	PayloadCode int
	Message     string
	Body        string
}

func (e *tokenExchangeError) Error() string {
	trimmed := strings.TrimSpace(e.Body)
	if e.StatusCode != 0 {
		return fmt.Sprintf("miot api failed: status=%d body=%s", e.StatusCode, trimmed)
	}
	return fmt.Sprintf("token exchange returned invalid payload: %s", trimmed)
}

type Client struct {
	httpClient      *http.Client
	region          string
	redirectURI     string
	uuid            string
	deviceID        string
	state           string
	host            string
	baseURL         string
	accessToken     string
	clientSecretB64 string
	aesKey          []byte
}

func NewClient(cfg *Config) (*Client, error) {
	if cfg == nil {
		return nil, errors.New("config is nil")
	}
	if err := cfg.EnsureUUID(); err != nil {
		return nil, err
	}
	region := cfg.Region
	if region == "" {
		region = DefaultRegion
	}
	if !allowedRegions[region] {
		return nil, fmt.Errorf("unsupported region: %s", region)
	}

	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}

	block, _ := pem.Decode(publicKeyPEM)
	if block == nil {
		return nil, errors.New("failed to decode miot public key")
	}
	pubAny, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	pub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("miot public key is not RSA")
	}
	secret, err := rsa.EncryptPKCS1v15(rand.Reader, pub, key)
	if err != nil {
		return nil, err
	}

	host := oauthAPIHostDefault
	if region != "cn" {
		host = region + "." + oauthAPIHostDefault
	}
	deviceID := projectCode + "." + cfg.UUID
	sum := sha1.Sum([]byte("d=" + deviceID))

	c := &Client{
		httpClient: &http.Client{
			Timeout: defaultRequestTimeout,
			Transport: &http.Transport{
				Proxy:             http.ProxyFromEnvironment,
				ForceAttemptHTTP2: false,
				TLSNextProto:     map[string]func(authority string, c *tls.Conn) http.RoundTripper{},
				MaxIdleConns:      100,
				IdleConnTimeout:   90 * time.Second,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		},
		region:          region,
		redirectURI:     cfg.RedirectURI,
		uuid:            cfg.UUID,
		deviceID:        deviceID,
		state:           fmt.Sprintf("%x", sum[:]),
		host:            host,
		baseURL:         "https://" + host,
		accessToken:     "",
		clientSecretB64: base64.StdEncoding.EncodeToString(secret),
		aesKey:          key,
	}
	if cfg.OAuth != nil {
		c.accessToken = cfg.OAuth.AccessToken
	}
	return c, nil
}

func SupportedRegions() []string {
	return []string{"cn", "de", "i2", "ru", "sg", "us"}
}

func IsPassportValidateTokenError(err error) bool {
	var exchangeErr *tokenExchangeError
	if !errors.As(err, &exchangeErr) {
		return false
	}
	return exchangeErr.PayloadCode == 9 && strings.Contains(exchangeErr.Message, "96008")
}

func (c *Client) Region() string {
	return c.region
}

func (c *Client) State() string {
	return c.state
}

func (c *Client) AuthURL(redirectURI string, skipConfirm bool) (string, error) {
	if redirectURI == "" {
		redirectURI = c.redirectURI
	}
	if redirectURI == "" {
		return "", errors.New("redirect URI is required")
	}
	params := []orderedQueryParam{
		{Key: "redirect_uri", Value: redirectURI},
		{Key: "client_id", Value: oauthClientID},
		{Key: "response_type", Value: "code"},
		{Key: "device_id", Value: c.deviceID},
		{Key: "state", Value: c.state},
		{Key: "skip_confirm", Value: pythonBool(skipConfirm)},
	}
	return oauthAuthURL + "?" + encodeOrderedQuery(params), nil
}

type authCodeTokenRequest struct {
	ClientID   string `json:"client_id"`
	RedirectURI string `json:"redirect_uri"`
	Code       string `json:"code"`
	DeviceID   string `json:"device_id"`
}

type refreshTokenRequest struct {
	ClientID     string `json:"client_id"`
	RedirectURI  string `json:"redirect_uri"`
	RefreshToken string `json:"refresh_token"`
}

func (c *Client) ExchangeCode(ctx context.Context, redirectURI, code, state string) (*OAuthInfo, error) {
	if state != c.state {
		return nil, fmt.Errorf("state mismatch: expected %s got %s", c.state, state)
	}
	if redirectURI == "" {
		redirectURI = c.redirectURI
	}
	if redirectURI == "" {
		return nil, errors.New("redirect URI is required")
	}
	data := authCodeTokenRequest{
		ClientID:    oauthClientID,
		RedirectURI: redirectURI,
		Code:        code,
		DeviceID:    c.deviceID,
	}
	info, err := c.getToken(ctx, data)
	if err != nil {
		return nil, err
	}
	c.accessToken = info.AccessToken
	user, err := c.GetUserInfo(ctx)
	if err != nil {
		return nil, err
	}
	info.UserInfo = user
	return info, nil
}

func (c *Client) RefreshToken(ctx context.Context, refreshToken string) (*OAuthInfo, error) {
	info, err := c.getToken(ctx, refreshTokenRequest{
		ClientID:     oauthClientID,
		RedirectURI:  c.redirectURI,
		RefreshToken: refreshToken,
	})
	if err != nil {
		return nil, err
	}
	c.accessToken = info.AccessToken
	return info, nil
}

func (c *Client) getToken(ctx context.Context, data interface{}) (*OAuthInfo, error) {
	raw, err := pythonStyleJSON(data)
	if err != nil {
		return nil, err
	}
	params := encodeOrderedQuery([]orderedQueryParam{{Key: "data", Value: raw}})
	requestURL := c.baseURL + "/app/v2/" + projectCode + "/oauth/get_token?" + params
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	req.Header.Set("User-Agent", "Python/3.12 aiohttp/3.13.3")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := readResponseBody(resp)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Result struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			ExpiresIn    int64  `json:"expires_in"`
		} `json:"result"`
	}
	_ = json.Unmarshal(body, &payload)
	if resp.StatusCode != http.StatusOK {
		return nil, &tokenExchangeError{
			StatusCode:  resp.StatusCode,
			PayloadCode: payload.Code,
			Message:     payload.Message,
			Body:        string(body),
		}
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if payload.Code != 0 || payload.Result.AccessToken == "" || payload.Result.RefreshToken == "" {
		return nil, &tokenExchangeError{
			PayloadCode: payload.Code,
			Message:     payload.Message,
			Body:        string(body),
		}
	}
	expires := time.Now().Unix() + int64(math.Floor(float64(payload.Result.ExpiresIn)*tokenExpiresRatio))
	return &OAuthInfo{
		AccessToken:  payload.Result.AccessToken,
		RefreshToken: payload.Result.RefreshToken,
		ExpiresTS:    expires,
	}, nil
}

func readResponseBody(resp *http.Response) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))) {
	case "gzip":
		reader, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return io.ReadAll(reader)
	case "deflate":
		reader, err := zlib.NewReader(resp.Body)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return io.ReadAll(reader)
	default:
		return io.ReadAll(resp.Body)
	}
}

type orderedQueryParam struct {
	Key   string
	Value string
}

func encodeOrderedQuery(params []orderedQueryParam) string {
	var b strings.Builder
	for i, param := range params {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(param.Key))
		b.WriteByte('=')
		b.WriteString(strings.ReplaceAll(url.QueryEscape(param.Value), "+", "%20"))
	}
	return b.String()
}

func pythonBool(v bool) string {
	if v {
		return "True"
	}
	return "False"
}

func pythonStyleJSON(v interface{}) (string, error) {
	switch value := v.(type) {
	case authCodeTokenRequest:
		return formatJSONObject([]orderedJSONField{
			{Key: "client_id", Value: value.ClientID},
			{Key: "redirect_uri", Value: value.RedirectURI},
			{Key: "code", Value: value.Code},
			{Key: "device_id", Value: value.DeviceID},
		})
	case refreshTokenRequest:
		return formatJSONObject([]orderedJSONField{
			{Key: "client_id", Value: value.ClientID},
			{Key: "redirect_uri", Value: value.RedirectURI},
			{Key: "refresh_token", Value: value.RefreshToken},
		})
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
}

type orderedJSONField struct {
	Key   string
	Value string
}

func formatJSONObject(fields []orderedJSONField) (string, error) {
	var b strings.Builder
	b.WriteByte('{')
	for i, field := range fields {
		if i > 0 {
			b.WriteString(", ")
		}
		keyJSON, err := strconv.Unquote(strconv.Quote(field.Key))
		if err != nil {
			return "", err
		}
		valueJSON, err := json.Marshal(field.Value)
		if err != nil {
			return "", err
		}
		b.WriteString(strconv.Quote(keyJSON))
		b.WriteString(": ")
		b.Write(valueJSON)
	}
	b.WriteByte('}')
	return b.String(), nil
}

func (c *Client) GetUserInfo(ctx context.Context) (*UserInfo, error) {
	if c.accessToken == "" {
		return nil, errMissingOAuth
	}
	params := url.Values{}
	params.Set("clientId", oauthClientID)
	params.Set("token", c.accessToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userProfileURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/x-www-form-urlencoded")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var profile struct {
		Code int `json:"code"`
		Data struct {
			UnionID    string `json:"unionId"`
			MiliaoNick string `json:"miliaoNick"`
			MiliaoIcon string `json:"miliaoIcon"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &profile); err != nil {
		return nil, err
	}
	if profile.Code != 0 || profile.Data.UnionID == "" || profile.Data.MiliaoNick == "" {
		return nil, fmt.Errorf("invalid user profile response: %s", strings.TrimSpace(string(body)))
	}
	var uid int64
	if err := c.postAPI(ctx, "/app/v2/oauth/get_uid_by_unionid", map[string]interface{}{
		"union_id": profile.Data.UnionID,
	}, &uid); err != nil {
		return nil, err
	}
	return &UserInfo{
		UID:      fmt.Sprintf("%d", uid),
		Nickname: profile.Data.MiliaoNick,
		Icon:     profile.Data.MiliaoIcon,
		UnionID:  profile.Data.UnionID,
	}, nil
}

func (c *Client) GetHomes(ctx context.Context, fetchShare bool) (map[string]HomeInfo, error) {
	var result struct {
		Homelist      []map[string]interface{} `json:"homelist"`
		ShareHomeList []map[string]interface{} `json:"share_home_list"`
		HasMore       bool                     `json:"has_more"`
		MaxID         string                   `json:"max_id"`
	}
	if err := c.postAPI(ctx, "/app/v2/homeroom/gethome", map[string]interface{}{
		"limit":           homeListLimit,
		"fetch_share":     fetchShare,
		"fetch_share_dev": fetchShare,
		"plat_form":       0,
		"app_ver":         9,
	}, &result); err != nil {
		return nil, err
	}

	homes := map[string]HomeInfo{}
	parseHome := func(home map[string]interface{}) {
		homeID := stringFromAny(home["id"])
		if homeID == "" {
			return
		}
		roomList := map[string]RoomInfo{}
		if rooms, ok := home["roomlist"].([]interface{}); ok {
			for _, roomRaw := range rooms {
				room, ok := roomRaw.(map[string]interface{})
				if !ok {
					continue
				}
				roomID := stringFromAny(room["id"])
				if roomID == "" {
					continue
				}
				roomList[roomID] = RoomInfo{
					RoomID:   roomID,
					RoomName: stringFromAny(room["name"]),
					CreateTS: int64FromAny(room["create_time"]),
					DIDs:     stringSliceFromAny(room["dids"]),
				}
			}
		}
		uid := stringFromAny(home["uid"])
		homes[homeID] = HomeInfo{
			HomeID:    homeID,
			HomeName:  stringFromAny(home["name"]),
			ShareHome: int64FromAny(home["shareflag"]) == 1,
			UID:       uid,
			RoomList:  roomList,
			CreateTS:  int64FromAny(home["create_time"]),
			DIDs:      stringSliceFromAny(home["dids"]),
			GroupID:   calcGroupID(uid, homeID),
			Address:   stringFromAny(home["address"]),
		}
	}
	for _, home := range result.Homelist {
		parseHome(home)
	}
	for _, home := range result.ShareHomeList {
		parseHome(home)
	}
	if result.HasMore && result.MaxID != "" {
		more, err := c.getDevRoomPage(ctx, result.MaxID)
		if err != nil {
			return nil, err
		}
		for homeID, extra := range more {
			home, ok := homes[homeID]
			if !ok {
				continue
			}
			home.DIDs = append(home.DIDs, extra.DIDs...)
			for roomID, roomInfo := range extra.RoomList {
				existing, ok := home.RoomList[roomID]
				if !ok {
					home.RoomList[roomID] = roomInfo
					continue
				}
				existing.DIDs = append(existing.DIDs, roomInfo.DIDs...)
				home.RoomList[roomID] = existing
			}
			homes[homeID] = home
		}
	}
	return homes, nil
}

func (c *Client) getDevRoomPage(ctx context.Context, maxID string) (map[string]HomeInfo, error) {
	var result struct {
		Info    []map[string]interface{} `json:"info"`
		HasMore bool                     `json:"has_more"`
		MaxID   string                   `json:"max_id"`
	}
	if err := c.postAPI(ctx, "/app/v2/homeroom/get_dev_room_page", map[string]interface{}{
		"start_id": maxID,
		"limit":    homeDeviceListLimit,
	}, &result); err != nil {
		return nil, err
	}
	homes := map[string]HomeInfo{}
	for _, home := range result.Info {
		homeID := stringFromAny(home["id"])
		if homeID == "" {
			continue
		}
		info := HomeInfo{
			HomeID:   homeID,
			DIDs:     stringSliceFromAny(home["dids"]),
			RoomList: map[string]RoomInfo{},
		}
		if rooms, ok := home["roomlist"].([]interface{}); ok {
			for _, roomRaw := range rooms {
				room, ok := roomRaw.(map[string]interface{})
				if !ok {
					continue
				}
				roomID := stringFromAny(room["id"])
				if roomID == "" {
					continue
				}
				info.RoomList[roomID] = RoomInfo{
					RoomID: roomID,
					DIDs:   stringSliceFromAny(room["dids"]),
				}
			}
		}
		homes[homeID] = info
	}
	if result.HasMore && result.MaxID != "" {
		next, err := c.getDevRoomPage(ctx, result.MaxID)
		if err != nil {
			return nil, err
		}
		for homeID, extra := range next {
			home := homes[homeID]
			home.DIDs = append(home.DIDs, extra.DIDs...)
			if home.RoomList == nil {
				home.RoomList = map[string]RoomInfo{}
			}
			for roomID, roomInfo := range extra.RoomList {
				existing := home.RoomList[roomID]
				existing.RoomID = roomID
				existing.DIDs = append(existing.DIDs, roomInfo.DIDs...)
				home.RoomList[roomID] = existing
			}
			homes[homeID] = home
		}
	}
	return homes, nil
}

func (c *Client) GetDevices(ctx context.Context, fetchShare bool) (map[string]DeviceInfo, error) {
	homes, err := c.GetHomes(ctx, fetchShare)
	if err != nil {
		return nil, err
	}
	deviceHomes := map[string]map[string]string{}
	var dids []string
	for _, home := range homes {
		for _, did := range home.DIDs {
			deviceHomes[did] = map[string]string{
				"home_id":   home.HomeID,
				"home_name": home.HomeName,
				"room_id":   home.HomeID,
				"room_name": home.HomeName,
				"group_id":  home.GroupID,
			}
			dids = append(dids, did)
		}
		for roomID, room := range home.RoomList {
			for _, did := range room.DIDs {
				deviceHomes[did] = map[string]string{
					"home_id":   home.HomeID,
					"home_name": home.HomeName,
					"room_id":   roomID,
					"room_name": room.RoomName,
					"group_id":  home.GroupID,
				}
				dids = append(dids, did)
			}
		}
	}
	dids = dedupeAndSort(dids)
	return c.getDevicesWithDIDs(ctx, dids, deviceHomes)
}

func (c *Client) getDevicesWithDIDs(ctx context.Context, dids []string, homeInfo map[string]map[string]string) (map[string]DeviceInfo, error) {
	out := map[string]DeviceInfo{}
	for start := 0; start < len(dids); start += deviceListChunkSize {
		end := start + deviceListChunkSize
		if end > len(dids) {
			end = len(dids)
		}
		chunk, err := c.getDeviceListPage(ctx, dids[start:end], "")
		if err != nil {
			return nil, err
		}
		for did, device := range chunk {
			if meta, ok := homeInfo[did]; ok {
				device.HomeID = meta["home_id"]
				device.HomeName = meta["home_name"]
				device.RoomID = meta["room_id"]
				device.RoomName = meta["room_name"]
				device.GroupID = meta["group_id"]
			}
			out[did] = device
		}
	}

	flat := map[string]DeviceInfo{}
	for did, device := range out {
		flat[did] = device
	}
	for did, device := range out {
		if idx := strings.LastIndex(did, ".s"); idx > 0 {
			parentDID := did[:idx]
			parent, ok := flat[parentDID]
			if !ok {
				continue
			}
			if parent.SubDevices == nil {
				parent.SubDevices = map[string]*DeviceInfo{}
			}
			part := did[idx+1:]
			copyDevice := device
			parent.SubDevices[part] = &copyDevice
			flat[parentDID] = parent
			delete(flat, did)
		}
	}
	return flat, nil
}

func (c *Client) GetProps(ctx context.Context, params []GetPropertyParam) ([]map[string]interface{}, error) {
	if len(params) == 0 {
		return nil, errors.New("get-props: params are required")
	}
	var result []map[string]interface{}
	payload := make([]GetPropertyParam, 0, len(params))
	for _, param := range params {
		if param.DID == "" || param.SIID == 0 || param.PIID == 0 {
			return nil, fmt.Errorf("get-props: invalid param: %+v", param)
		}
		payload = append(payload, param)
	}
	if err := c.postAPI(ctx, "/app/v2/miotspec/prop/get", map[string]interface{}{
		"datasource": 1,
		"params":     payload,
	}, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Client) GetProp(ctx context.Context, param GetPropertyParam) (map[string]interface{}, error) {
	result, err := c.GetProps(ctx, []GetPropertyParam{param})
	if err != nil {
		return nil, err
	}
	if len(result) != 1 {
		return nil, fmt.Errorf("unexpected get-prop result: %#v", result)
	}
	return result[0], nil
}

func (c *Client) getDeviceListPage(ctx context.Context, dids []string, startDID string) (map[string]DeviceInfo, error) {
	payload := map[string]interface{}{
		"limit":            deviceListPageLimit,
		"get_split_device": true,
		"dids":             dids,
	}
	if startDID != "" {
		payload["start_did"] = startDID
	}
	var result struct {
		List         []map[string]interface{} `json:"list"`
		HasMore      bool                     `json:"has_more"`
		NextStartDID string                   `json:"next_start_did"`
	}
	if err := c.postAPI(ctx, "/app/v2/home/device_list_page", payload, &result); err != nil {
		return nil, err
	}
	devices := map[string]DeviceInfo{}
	for _, raw := range result.List {
		did := stringFromAny(raw["did"])
		model := stringFromAny(raw["model"])
		if did == "" || model == "" {
			continue
		}
		device := DeviceInfo{
			DID:          did,
			Name:         stringFromAny(raw["name"]),
			UID:          stringFromAny(raw["uid"]),
			URN:          stringFromAny(raw["spec_type"]),
			Model:        model,
			Manufacturer: firstToken(model, "."),
			ConnectType:  int(int64FromAny(raw["pid"])),
			PID:          int(int64FromAny(raw["pid"])),
			Token:        stringFromAny(raw["token"]),
			Online:       boolFromAny(raw["isOnline"]),
			VoiceCtrl:    int(int64FromAny(raw["voice_ctrl"])),
			OrderTime:    int64FromAny(raw["orderTime"]),
			Icon:         stringFromAny(raw["icon"]),
			ParentID:     stringFromAny(raw["parent_id"]),
			LocalIP:      stringFromAny(raw["local_ip"]),
			SSID:         stringFromAny(raw["ssid"]),
			BSSID:        stringFromAny(raw["bssid"]),
		}
		if v, ok := optionalInt(raw["rssi"]); ok {
			device.RSSI = &v
		}
		if owner, ok := raw["owner"].(map[string]interface{}); ok {
			device.OwnerID = stringFromAny(owner["userid"])
			device.OwnerNickname = stringFromAny(owner["nickname"])
		}
		if extra, ok := raw["extra"].(map[string]interface{}); ok {
			device.FWVersion = stringFromAny(extra["fw_version"])
			device.MCUVersion = stringFromAny(extra["mcu_version"])
			device.Platform = stringFromAny(extra["platform"])
			device.IsSetPincode = int(int64FromAny(extra["isSetPincode"]))
			device.PincodeType = int(int64FromAny(extra["pincodeType"]))
		}
		devices[did] = device
	}
	if result.HasMore && result.NextStartDID != "" {
		next, err := c.getDeviceListPage(ctx, dids, result.NextStartDID)
		if err != nil {
			return nil, err
		}
		for did, device := range next {
			devices[did] = device
		}
	}
	return devices, nil
}

func (c *Client) SetProp(ctx context.Context, param SetPropertyParam) (map[string]interface{}, error) {
	var result []map[string]interface{}
	if err := c.postAPI(ctx, "/app/v2/miotspec/prop/set", map[string]interface{}{
		"params": []SetPropertyParam{param},
	}, &result); err != nil {
		return nil, err
	}
	if len(result) != 1 {
		return nil, fmt.Errorf("unexpected set-prop result: %#v", result)
	}
	return result[0], nil
}

func (c *Client) SetProps(ctx context.Context, params []SetPropertyParam) ([]map[string]interface{}, error) {
	if len(params) == 0 {
		return nil, errors.New("set-props: params are required")
	}
	var result []map[string]interface{}
	if err := c.postAPI(ctx, "/app/v2/miotspec/prop/set", map[string]interface{}{
		"params": params,
	}, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Client) Action(ctx context.Context, param ActionParam) (map[string]interface{}, error) {
	var result map[string]interface{}
	if err := c.postAPI(ctx, "/app/v2/miotspec/action", map[string]interface{}{
		"params": param,
	}, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Client) Actions(ctx context.Context, params []ActionParam) ([]map[string]interface{}, error) {
	if len(params) == 0 {
		return nil, errors.New("actions: params are required")
	}
	results := make([]map[string]interface{}, 0, len(params))
	for _, param := range params {
		result, err := c.Action(ctx, param)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func (c *Client) GetScenes(ctx context.Context, fetchShare bool) (map[string]SceneInfo, error) {
	homes, err := c.GetHomes(ctx, fetchShare)
	if err != nil {
		return nil, err
	}
	scenes := map[string]SceneInfo{}
	for _, home := range homes {
		var result []map[string]interface{}
		if err := c.postAPI(ctx, "/app/appgateway/miot/appsceneservice/AppSceneService/GetManualSceneList", map[string]interface{}{
			"home_id":   home.HomeID,
			"owner_uid": home.UID,
			"source":    "zkp",
			"get_type":  2,
		}, &result); err != nil {
			return nil, err
		}
		for _, scene := range result {
			sceneID := stringFromAny(scene["scene_id"])
			if sceneID == "" {
				continue
			}
			roomID := stringFromAny(scene["room_id"])
			roomName := ""
			if room, ok := home.RoomList[roomID]; ok {
				roomName = room.RoomName
			}
			var enabledPtr *bool
			if raw, ok := scene["enable"]; ok {
				enabled := boolFromAny(raw)
				enabledPtr = &enabled
			}
			scenes[sceneID] = SceneInfo{
				SceneID:   sceneID,
				SceneName: stringFromAny(scene["scene_name"]),
				UID:       home.UID,
				UpdateTS:  int64FromAny(scene["update_time"]),
				HomeID:    home.HomeID,
				HomeName:  home.HomeName,
				RoomID:    roomID,
				RoomName:  roomName,
				Icon:      stringFromAny(scene["icon"]),
				Enabled:   enabledPtr,
				DIDs:      stringSliceFromAny(scene["dids"]),
				PDIDs:     intSliceFromAny(scene["pd_ids"]),
			}
		}
	}
	return scenes, nil
}

func (c *Client) RunScene(ctx context.Context, scene SceneInfo) (bool, error) {
	if scene.SceneID == "" || scene.UID == "" {
		return false, errors.New("scene-run: scene_id and uid are required")
	}
	var result bool
	payload := map[string]interface{}{
		"owner_uid":  scene.UID,
		"scene_id":   scene.SceneID,
		"scene_type": 2,
	}
	if scene.HomeID != "" {
		payload["home_id"] = scene.HomeID
	}
	if scene.RoomID != "" {
		payload["room_id"] = scene.RoomID
	}
	if err := c.postAPI(ctx, "/app/appgateway/miot/appsceneservice/AppSceneService/NewRunScene", payload, &result); err != nil {
		return false, err
	}
	return result, nil
}

func (c *Client) postAPI(ctx context.Context, path string, payload interface{}, out interface{}) error {
	if c.accessToken == "" {
		return errMissingOAuth
	}
	cipherText, err := c.encryptPayload(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewBufferString(cipherText))
	if err != nil {
		return err
	}
	for k, v := range c.requestHeaders() {
		req.Header.Set(k, v)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("miot api failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	plain, err := c.decryptPayload(string(body))
	if err != nil {
		return err
	}
	var envelope struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(plain, &envelope); err != nil {
		return err
	}
	if envelope.Code != 0 {
		return fmt.Errorf("miot api error: code=%d message=%s", envelope.Code, envelope.Message)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(envelope.Result, out)
}

func (c *Client) requestHeaders() map[string]string {
	return map[string]string{
		"Content-Type":    "text/plain",
		"User-Agent":      defaultUserAgent,
		"X-Client-BizId":  xClientBizID,
		"X-Encrypt-Type":  xEncryptType,
		"X-Client-AppId":  oauthClientID,
		"X-Client-Secret": c.clientSecretB64,
		"Host":            c.host,
		// Xiaomi's MiOT API expects "Bearer<token>" (no space), which is
// non-standard (RFC 6750 specifies "Bearer <token>") but matches
// Miloco's implementation. Including a space causes 96008 errors.
"Authorization": "Bearer" + c.accessToken,
	}
}

func (c *Client) encryptPayload(payload interface{}) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(c.aesKey)
	if err != nil {
		return "", err
	}
	padded := pkcs7Pad(raw, block.BlockSize())
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, c.aesKey).CryptBlocks(out, padded)
	return base64.StdEncoding.EncodeToString(out), nil
}

func (c *Client) decryptPayload(payload string) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(c.aesKey)
	if err != nil {
		return nil, err
	}
	if len(data)%block.BlockSize() != 0 {
		return nil, errors.New("invalid encrypted payload length")
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, c.aesKey).CryptBlocks(out, data)
	return pkcs7Unpad(out, block.BlockSize())
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - (len(data) % blockSize)
	return append(data, bytes.Repeat([]byte{byte(pad)}, pad)...)
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("invalid padding input")
	}
	pad := int(data[len(data)-1])
	if pad == 0 || pad > blockSize || pad > len(data) {
		return nil, errors.New("invalid padding size")
	}
	for _, b := range data[len(data)-pad:] {
		if int(b) != pad {
			return nil, errors.New("invalid padding bytes")
		}
	}
	return data[:len(data)-pad], nil
}

func calcGroupID(uid, homeID string) string {
	sum := sha1.Sum([]byte(uid + homeID))
	return fmt.Sprintf("%x", sum[:8])
}

func int64FromAny(v interface{}) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case float32:
		return int64(x)
	case int:
		return int64(x)
	case int64:
		return x
	case json.Number:
		i, _ := x.Int64()
		return i
	case string:
		var n json.Number = json.Number(x)
		i, _ := n.Int64()
		return i
	default:
		return 0
	}
}

func boolFromAny(v interface{}) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case int:
		return x != 0
	case string:
		return x == "true" || x == "1"
	default:
		return false
	}
}

func stringSliceFromAny(v interface{}) []string {
	items, ok := v.([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s := fmt.Sprint(item)
		if s == "" || s == "<nil>" {
			continue
		}
		out = append(out, s)
	}
	return out
}

func optionalInt(v interface{}) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case int:
		return x, true
	case json.Number:
		i, err := x.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	default:
		return 0, false
	}
}

func intSliceFromAny(v interface{}) []int {
	items, ok := v.([]interface{})
	if !ok {
		return nil
	}
	out := make([]int, 0, len(items))
	for _, item := range items {
		if value, ok := optionalInt(item); ok {
			out = append(out, value)
		}
	}
	return out
}

func stringFromAny(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return fmt.Sprintf("%.0f", x)
	case float32:
		return fmt.Sprintf("%.0f", x)
	case int:
		return fmt.Sprintf("%d", x)
	case int64:
		return fmt.Sprintf("%d", x)
	default:
		return fmt.Sprint(x)
	}
}

func dedupeAndSort(items []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}

func firstToken(s, sep string) string {
	parts := strings.SplitN(s, sep, 2)
	if len(parts) == 0 {
		return s
	}
	return parts[0]
}
