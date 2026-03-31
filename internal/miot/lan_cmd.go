package miot

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"time"
)

const (
	miioPort       = 54321
	miioMagic      = 0x2131
	miioHeaderLen  = 32
	miioMaxPayload = 65536
)

var miioMsgID uint32

// LANDevice holds the info needed to talk to a device over LAN.
type LANDevice struct {
	DID   uint32
	IP    string
	Token []byte // 16 bytes, from cloud DeviceInfo.Token
}

// ParseDeviceToken parses a hex token string into 16 bytes.
func ParseDeviceToken(hexToken string) ([]byte, error) {
	b, err := hex.DecodeString(hexToken)
	if err != nil {
		return nil, fmt.Errorf("invalid device token hex: %w", err)
	}
	if len(b) != 16 {
		return nil, fmt.Errorf("device token must be 16 bytes, got %d", len(b))
	}
	return b, nil
}

func miioKey(token []byte) []byte {
	h := md5.Sum(token)
	return h[:]
}

func miioIV(token []byte) []byte {
	key := miioKey(token)
	combined := append(key, token...)
	h := md5.Sum(combined)
	return h[:]
}

func miioEncrypt(token, payload []byte) ([]byte, error) {
	key := miioKey(token)
	iv := miioIV(token)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	padded := pkcs7Pad(payload, block.BlockSize())
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)
	return out, nil
}

func miioDecrypt(token, ciphertext []byte) ([]byte, error) {
	key := miioKey(token)
	iv := miioIV(token)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, ciphertext)
	return pkcs7Unpad(out, block.BlockSize())
}

func miioChecksum(header []byte, token, payload []byte) [16]byte {
	h := md5.New()
	h.Write(header[:16])
	h.Write(token)
	h.Write(payload)
	var sum [16]byte
	copy(sum[:], h.Sum(nil))
	return sum
}

// miioHandshake sends a hello packet and returns the device ID and timestamp.
func miioHandshake(ctx context.Context, conn *net.UDPConn, addr *net.UDPAddr) (uint32, uint32, error) {
	hello := make([]byte, miioHeaderLen)
	binary.BigEndian.PutUint16(hello[0:2], miioMagic)
	binary.BigEndian.PutUint16(hello[2:4], miioHeaderLen)
	for i := 4; i < miioHeaderLen; i++ {
		hello[i] = 0xff
	}
	if _, err := conn.WriteToUDP(hello, addr); err != nil {
		return 0, 0, err
	}

	buf := make([]byte, miioHeaderLen)
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(5 * time.Second)
	}
	if err := conn.SetReadDeadline(deadline); err != nil {
		return 0, 0, err
	}
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		return 0, 0, fmt.Errorf("handshake: %w", err)
	}
	if n < miioHeaderLen {
		return 0, 0, errors.New("handshake: response too short")
	}
	if binary.BigEndian.Uint16(buf[0:2]) != miioMagic {
		return 0, 0, errors.New("handshake: bad magic")
	}
	deviceID := binary.BigEndian.Uint32(buf[8:12])
	stamp := binary.BigEndian.Uint32(buf[12:16])
	return deviceID, stamp, nil
}

func buildMiioPacket(deviceID, stamp uint32, token, encrypted []byte) []byte {
	pktLen := miioHeaderLen + len(encrypted)
	pkt := make([]byte, pktLen)
	binary.BigEndian.PutUint16(pkt[0:2], miioMagic)
	binary.BigEndian.PutUint16(pkt[2:4], uint16(pktLen))
	// bytes 4-7: reserved (0)
	binary.BigEndian.PutUint32(pkt[8:12], deviceID)
	binary.BigEndian.PutUint32(pkt[12:16], stamp+1)
	// bytes 16-31: placeholder for checksum
	copy(pkt[miioHeaderLen:], encrypted)
	checksum := miioChecksum(pkt, token, encrypted)
	copy(pkt[16:32], checksum[:])
	return pkt
}

// LANCommand sends a JSON-RPC command to a device over LAN and returns the response.
func LANCommand(ctx context.Context, device LANDevice, method string, params interface{}) (json.RawMessage, error) {
	id := atomic.AddUint32(&miioMsgID, 1)
	cmd := map[string]interface{}{
		"id":     id,
		"method": method,
		"params": params,
	}
	cmdJSON, err := json.Marshal(cmd)
	if err != nil {
		return nil, err
	}

	addr := &net.UDPAddr{IP: net.ParseIP(device.IP), Port: miioPort}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	// Handshake to get device stamp
	deviceID, stamp, err := miioHandshake(ctx, conn, addr)
	if err != nil {
		return nil, err
	}
	if device.DID != 0 && device.DID != deviceID {
		return nil, fmt.Errorf("device ID mismatch: expected %d, got %d", device.DID, deviceID)
	}

	// Encrypt and send command
	encrypted, err := miioEncrypt(device.Token, cmdJSON)
	if err != nil {
		return nil, err
	}
	pkt := buildMiioPacket(deviceID, stamp, device.Token, encrypted)
	if _, err := conn.WriteToUDP(pkt, addr); err != nil {
		return nil, err
	}

	// Read response
	buf := make([]byte, miioMaxPayload)
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(5 * time.Second)
	}
	if err := conn.SetReadDeadline(deadline); err != nil {
		return nil, err
	}
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if n < miioHeaderLen {
		return nil, errors.New("response too short")
	}
	if binary.BigEndian.Uint16(buf[0:2]) != miioMagic {
		return nil, errors.New("response: bad magic")
	}
	payloadLen := int(binary.BigEndian.Uint16(buf[2:4])) - miioHeaderLen
	if payloadLen <= 0 || miioHeaderLen+payloadLen > n {
		return nil, errors.New("response: invalid length")
	}
	decrypted, err := miioDecrypt(device.Token, buf[miioHeaderLen:miioHeaderLen+payloadLen])
	if err != nil {
		return nil, fmt.Errorf("decrypt response: %w", err)
	}

	var resp struct {
		ID     uint32          `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(decrypted, &resp); err != nil {
		return nil, fmt.Errorf("parse response: %w (raw: %s)", err, string(decrypted))
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("device error: code=%d message=%s", resp.Error.Code, resp.Error.Message)
	}
	return resp.Result, nil
}

// LANGetProp gets a property from a device over LAN.
func LANGetProp(ctx context.Context, device LANDevice, siid, piid int) (map[string]interface{}, error) {
	params := []map[string]interface{}{
		{"did": fmt.Sprintf("%d", device.DID), "siid": siid, "piid": piid},
	}
	result, err := LANCommand(ctx, device, "get_properties", params)
	if err != nil {
		return nil, err
	}
	var props []map[string]interface{}
	if err := json.Unmarshal(result, &props); err != nil {
		return nil, err
	}
	if len(props) == 0 {
		return nil, errors.New("empty get_properties response")
	}
	return props[0], nil
}

// LANSetProp sets a property on a device over LAN.
func LANSetProp(ctx context.Context, device LANDevice, siid, piid int, value interface{}) (map[string]interface{}, error) {
	params := []map[string]interface{}{
		{"did": fmt.Sprintf("%d", device.DID), "siid": siid, "piid": piid, "value": value},
	}
	result, err := LANCommand(ctx, device, "set_properties", params)
	if err != nil {
		return nil, err
	}
	var props []map[string]interface{}
	if err := json.Unmarshal(result, &props); err != nil {
		return nil, err
	}
	if len(props) == 0 {
		return nil, errors.New("empty set_properties response")
	}
	return props[0], nil
}

// LANAction runs an action on a device over LAN.
func LANAction(ctx context.Context, device LANDevice, siid, aiid int, in []interface{}) (map[string]interface{}, error) {
	params := map[string]interface{}{
		"did":  fmt.Sprintf("%d", device.DID),
		"siid": siid,
		"aiid": aiid,
		"in":   in,
	}
	result, err := LANCommand(ctx, device, "action", params)
	if err != nil {
		return nil, err
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(result, &resp); err != nil {
		// Some actions return just "ok" or empty
		return map[string]interface{}{"result": string(result)}, nil
	}
	return resp, nil
}
