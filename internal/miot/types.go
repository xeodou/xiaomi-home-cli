package miot

type OAuthInfo struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresTS    int64     `json:"expires_ts"`
	UserInfo     *UserInfo `json:"user_info,omitempty"`
}

type UserInfo struct {
	UID      string `json:"uid"`
	Nickname string `json:"nickname"`
	Icon     string `json:"icon,omitempty"`
	UnionID  string `json:"union_id"`
}

type RoomInfo struct {
	RoomID   string   `json:"room_id"`
	RoomName string   `json:"room_name"`
	CreateTS int64    `json:"create_ts"`
	DIDs     []string `json:"dids"`
}

type HomeInfo struct {
	HomeID    string              `json:"home_id"`
	HomeName  string              `json:"home_name"`
	ShareHome bool                `json:"share_home"`
	UID       string              `json:"uid"`
	RoomList  map[string]RoomInfo `json:"room_list"`
	CreateTS  int64               `json:"create_ts"`
	DIDs      []string            `json:"dids"`
	GroupID   string              `json:"group_id"`
	CityID    *int                `json:"city_id,omitempty"`
	Longitude *float64            `json:"longitude,omitempty"`
	Latitude  *float64            `json:"latitude,omitempty"`
	Address   string              `json:"address,omitempty"`
}

type DeviceInfo struct {
	DID           string                 `json:"did"`
	Name          string                 `json:"name"`
	UID           string                 `json:"uid"`
	URN           string                 `json:"urn,omitempty"`
	Model         string                 `json:"model"`
	Manufacturer  string                 `json:"manufacturer,omitempty"`
	ConnectType   int                    `json:"connect_type"`
	PID           int                    `json:"pid"`
	Token         string                 `json:"token,omitempty"`
	Online        bool                   `json:"online"`
	VoiceCtrl     int                    `json:"voice_ctrl"`
	OrderTime     int64                  `json:"order_time"`
	IsSetPincode  int                    `json:"is_set_pincode,omitempty"`
	PincodeType   int                    `json:"pincode_type,omitempty"`
	HomeID        string                 `json:"home_id,omitempty"`
	HomeName      string                 `json:"home_name,omitempty"`
	RoomID        string                 `json:"room_id,omitempty"`
	RoomName      string                 `json:"room_name,omitempty"`
	GroupID       string                 `json:"group_id,omitempty"`
	RSSI          *int                   `json:"rssi,omitempty"`
	LANStatus     *bool                  `json:"lan_status,omitempty"`
	LocalIP       string                 `json:"local_ip,omitempty"`
	SSID          string                 `json:"ssid,omitempty"`
	BSSID         string                 `json:"bssid,omitempty"`
	Icon          string                 `json:"icon,omitempty"`
	ParentID      string                 `json:"parent_id,omitempty"`
	OwnerID       string                 `json:"owner_id,omitempty"`
	OwnerNickname string                 `json:"owner_nickname,omitempty"`
	FWVersion     string                 `json:"fw_version,omitempty"`
	MCUVersion    string                 `json:"mcu_version,omitempty"`
	Platform      string                 `json:"platform,omitempty"`
	SubDevices    map[string]*DeviceInfo `json:"sub_devices,omitempty"`
}

type GetPropertyParam struct {
	DID  string `json:"did"`
	SIID int    `json:"siid"`
	PIID int    `json:"piid"`
}

type SetPropertyParam struct {
	DID   string      `json:"did"`
	SIID  int         `json:"siid"`
	PIID  int         `json:"piid"`
	Value interface{} `json:"value"`
}

type ActionParam struct {
	DID  string        `json:"did"`
	SIID int           `json:"siid"`
	AIID int           `json:"aiid"`
	In   []interface{} `json:"in"`
}

type SceneInfo struct {
	SceneID   string   `json:"scene_id"`
	SceneName string   `json:"scene_name"`
	UID       string   `json:"uid"`
	UpdateTS  int64    `json:"update_ts"`
	HomeID    string   `json:"home_id"`
	HomeName  string   `json:"home_name,omitempty"`
	RoomID    string   `json:"room_id,omitempty"`
	RoomName  string   `json:"room_name,omitempty"`
	Icon      string   `json:"icon,omitempty"`
	Enabled   *bool    `json:"enabled,omitempty"`
	DIDs      []string `json:"dids,omitempty"`
	PDIDs     []int    `json:"pd_ids,omitempty"`
}
