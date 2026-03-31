package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"xiaomi-home-cli/internal/miot"
)

func Run(args []string, stdout, stderr io.Writer) int {
	args, jsonErrors := extractGlobalFlags(args)
	if jsonErrors {
		var errBuf bytes.Buffer
		code := runDispatch(args, stdout, &errBuf)
		if code == 0 {
			_, _ = io.Copy(stderr, &errBuf)
			return 0
		}
		message := strings.TrimSpace(errBuf.String())
		if message == "" {
			message = "command failed"
		}
		writeJSON(stderr, map[string]interface{}{
			"error": map[string]interface{}{
				"command":   firstArg(args),
				"exit_code": code,
				"message":   message,
			},
		})
		return code
	}
	return runDispatch(args, stdout, stderr)
}

func runDispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printHelp(stdout)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		printHelp(stdout)
		return 0
	case "self-upgrade":
		return runSelfUpgrade(args[1:], stdout, stderr)
	case "auth":
		return dispatchAuth(args[1:], stdout, stderr)
	case "device":
		return dispatchDevice(args[1:], stdout, stderr)
	case "home":
		return dispatchHome(args[1:], stdout, stderr)
	case "scene":
		return dispatchScene(args[1:], stdout, stderr)
	case "prop":
		return dispatchProp(args[1:], stdout, stderr)
	case "action":
		return dispatchAction(args[1:], stdout, stderr)
	case "config":
		return dispatchConfig(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n\n", args[0])
		printHelp(stderr)
		return 2
	}
}

func dispatchAuth(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runAuth(nil, stdout, stderr)
	}
	switch args[0] {
	case "help", "-h", "--help":
		printAuthHelp(stdout)
		return 0
	case "login":
		return runAuth(args[1:], stdout, stderr)
	case "status":
		return runWhoAmI(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown auth command: %s\n\n", args[0])
		printAuthHelp(stderr)
		return 2
	}
}

func dispatchDevice(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printDeviceHelp(stdout)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		printDeviceHelp(stdout)
		return 0
	case "list":
		return runDevices(args[1:], stdout, stderr)
	case "info":
		return runDeviceInfo(args[1:], stdout, stderr)
	case "spec":
		return runSpec(args[1:], stdout, stderr)
	case "scan":
		return runLANScan(args[1:], stdout, stderr)
	case "camera":
		return dispatchDeviceCamera(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown device command: %s\n\n", args[0])
		printDeviceHelp(stderr)
		return 2
	}
}

func dispatchDeviceCamera(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printDeviceCameraHelp(stdout)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		printDeviceCameraHelp(stdout)
		return 0
	case "list":
		return runCameraList(args[1:], stdout, stderr)
	case "info":
		return runCameraInfo(args[1:], stdout, stderr)
	case "bridge":
		return runCameraBridge(args[1:], stdout, stderr)
	case "live":
		return runCameraLive(args[1:], stdout, stderr)
	case "snapshot":
		return runCameraSnapshot(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown device camera command: %s\n\n", args[0])
		printDeviceCameraHelp(stderr)
		return 2
	}
}

func dispatchHome(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runHomes(nil, stdout, stderr)
	}
	switch args[0] {
	case "help", "-h", "--help":
		printHomeHelp(stdout)
		return 0
	case "list":
		return runHomes(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown home command: %s\n\n", args[0])
		printHomeHelp(stderr)
		return 2
	}
}

func dispatchScene(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printSceneHelp(stdout)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		printSceneHelp(stdout)
		return 0
	case "list":
		return runScenes(args[1:], stdout, stderr)
	case "run":
		return runSceneRun(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown scene command: %s\n\n", args[0])
		printSceneHelp(stderr)
		return 2
	}
}

func dispatchProp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printPropHelp(stdout)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		printPropHelp(stdout)
		return 0
	case "get":
		return runGetProp(args[1:], stdout, stderr)
	case "gets":
		return runGetProps(args[1:], stdout, stderr)
	case "set":
		return runSetProp(args[1:], stdout, stderr)
	case "sets":
		return runSetProps(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown prop command: %s\n\n", args[0])
		printPropHelp(stderr)
		return 2
	}
}

func dispatchAction(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printActionHelp(stdout)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		printActionHelp(stdout)
		return 0
	case "run":
		return runAction(args[1:], stdout, stderr)
	case "batch":
		return runActions(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown action command: %s\n\n", args[0])
		printActionHelp(stderr)
		return 2
	}
}

func dispatchConfig(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runConfig(nil, stdout, stderr)
	}
	switch args[0] {
	case "help", "-h", "--help":
		printConfigHelp(stdout)
		return 0
	case "show":
		return runConfig(args[1:], stdout, stderr)
	case "set":
		return runConfigSet(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown config command: %s\n\n", args[0])
		printConfigHelp(stderr)
		return 2
	}
}

func printHelp(w io.Writer) {
	fmt.Fprintln(w, "xiaomi-home-cli: Xiaomi Home / MiOT CLI")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  auth      Authenticate with Xiaomi account")
	fmt.Fprintln(w, "  device    Manage devices (list, info, spec, scan, camera)")
	fmt.Fprintln(w, "  home      Manage homes and rooms")
	fmt.Fprintln(w, "  scene     Manage automation scenes")
	fmt.Fprintln(w, "  prop      Get/set MiOT device properties (--lan for local network)")
	fmt.Fprintln(w, "  action    Run MiOT device actions (--lan for local network)")
	fmt.Fprintln(w, "  config    Show and update configuration")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "  self-upgrade  Download and install the latest release")
	fmt.Fprintln(w, "")
	fmt.Fprintf(w, "Config: %s\n", miot.DefaultConfigPath())
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Global flags:")
	fmt.Fprintln(w, "  --json         Output as JSON")
	fmt.Fprintln(w, "  --json-errors  Output errors as JSON on stderr")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Run '<command> help' for details on a command.")
}

func printAuthHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: xiaomi-home-cli auth <command>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  login     Authenticate with Xiaomi (default)")
	fmt.Fprintln(w, "  status    Show current Xiaomi account")
}

func printDeviceHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: xiaomi-home-cli device <command>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  list      List all devices (cached; --force-refresh to update)")
	fmt.Fprintln(w, "  info      Show one device")
	fmt.Fprintln(w, "  spec      Show MiOT spec/capabilities for a device")
	fmt.Fprintln(w, "  scan      Detect devices on local network (UDP broadcast)")
	fmt.Fprintln(w, "  camera    Camera device commands")
}

func printDeviceCameraHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: xiaomi-home-cli device camera <command>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  list      List cameras")
	fmt.Fprintln(w, "  info      Show one camera")
	fmt.Fprintln(w, "  bridge    Print micam bridge config")
	fmt.Fprintln(w, "  live      Show RTSP stream URL for a camera")
	fmt.Fprintln(w, "  snapshot  Grab one frame (requires ffmpeg)")
}

func printHomeHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: xiaomi-home-cli home <command>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  list    List homes and rooms (default)")
}

func printSceneHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: xiaomi-home-cli scene <command>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  list    List manual scenes")
	fmt.Fprintln(w, "  run     Execute a scene")
}

func printPropHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: xiaomi-home-cli prop <command>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  get     Get one device property")
	fmt.Fprintln(w, "  gets    Batch get properties")
	fmt.Fprintln(w, "  set     Set one device property")
	fmt.Fprintln(w, "  sets    Batch set properties")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Use --lan to send commands over the local network instead of cloud.")
	fmt.Fprintln(w, "LAN mode uses cached device info; run 'device list --force-refresh' first.")
}

func printActionHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: xiaomi-home-cli action <command>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  run     Execute one device action")
	fmt.Fprintln(w, "  batch   Execute multiple device actions")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Use --lan to send commands over the local network instead of cloud.")
	fmt.Fprintln(w, "LAN mode uses cached device info; run 'device list --force-refresh' first.")
}

func printConfigHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: xiaomi-home-cli config <command>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  show    Print current config (default)")
	fmt.Fprintln(w, "  set     Update config (--region, --rtsp-base)")
}

func runWhoAmI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("whoami", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	jsonOut := fs.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	cfg, _, code := loadAuthorizedClient("whoami", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	if cfg.OAuth == nil || cfg.OAuth.UserInfo == nil {
		fmt.Fprintln(stderr, "whoami: missing cached user info")
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, cfg.OAuth.UserInfo)
		return 0
	}
	u := cfg.OAuth.UserInfo
	fmt.Fprintf(stdout, "uid=%s\nnickname=%s\nunion_id=%s\n", u.UID, u.Nickname, u.UnionID)
	return 0
}

func runConfigSet(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("config-set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", miot.DefaultConfigPath(), "config file")
	setRegion := fs.String("region", "", "Xiaomi cloud region: cn/de/i2/ru/sg/us")
	setRTSPBase := fs.String("rtsp-base", "", "go2rtc RTSP base URL, e.g. rtsp://host:8554")
	jsonOut := fs.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}

	cfg, err := miot.LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	available := miot.SupportedRegions()
	updated := false

	if *setRegion != "" {
		next := strings.TrimSpace(*setRegion)
		if !containsString(available, next) {
			fmt.Fprintf(stderr, "region: unsupported region %q; allowed: %s\n", next, strings.Join(available, ", "))
			return 2
		}
		cfg.Region = next
		updated = true
	}
	if *setRTSPBase != "" {
		cfg.RTSPBase = strings.TrimSpace(*setRTSPBase)
		updated = true
	}
	if updated {
		if err := miot.SaveConfig(*cfgPath, cfg); err != nil {
			fmt.Fprintf(stderr, "save config: %v\n", err)
			return 1
		}
	}

	if *jsonOut {
		writeJSON(stdout, map[string]interface{}{
			"region":    cfg.Region,
			"rtsp_base": cfg.RTSPBase,
			"available": available,
			"updated":   updated,
		})
		return 0
	}
	fmt.Fprintf(stdout, "region=%s\n", cfg.Region)
	if cfg.RTSPBase != "" {
		fmt.Fprintf(stdout, "rtsp_base=%s\n", cfg.RTSPBase)
	}
	fmt.Fprintf(stdout, "available: %s\n", strings.Join(available, ", "))
	if updated {
		fmt.Fprintln(stdout, "(updated)")
	}
	return 0
}

func runHomes(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("homes", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	jsonOut := fs.Bool("json", false, "print JSON")
	fetchShare := fs.Bool("share", true, "include shared homes")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	cfg, client, code := loadAuthorizedClient("homes", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	_ = cfg
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	homes, err := client.GetHomes(ctx, *fetchShare)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, homes)
		return 0
	}
	ids := sortedHomeIDs(homes)
	for _, homeID := range ids {
		home := homes[homeID]
		fmt.Fprintf(stdout, "- %s  home=%s  dids=%d\n", home.HomeID, home.HomeName, len(home.DIDs))
		roomIDs := sortedRoomIDs(home.RoomList)
		for _, roomID := range roomIDs {
			room := home.RoomList[roomID]
			fmt.Fprintf(stdout, "  room=%s  dids=%d\n", room.RoomName, len(room.DIDs))
		}
	}
	return 0
}

func runDevices(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("devices", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	jsonOut := fs.Bool("json", false, "print JSON")
	fetchShare := fs.Bool("share", true, "include shared homes")
	refresh := fs.Bool("force-refresh", false, "fetch from cloud and update cache")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	cfg, client, code := loadAuthorizedClient("devices", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	// Use cached devices unless --force-refresh or cache is empty
	devices := cfg.Devices
	if *refresh || len(devices) == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var err error
		devices, err = client.GetDevices(ctx, *fetchShare)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		cfg.Devices = devices
		if err := miot.SaveConfig(*cfgPath, cfg); err != nil {
			fmt.Fprintf(stderr, "save device cache: %v\n", err)
		}
	}
	if *jsonOut {
		writeJSON(stdout, devices)
		return 0
	}
	for _, did := range sortedDeviceIDs(devices) {
		d := devices[did]
		fmt.Fprintf(stdout, "- %s  name=%s  room=%s  model=%s  online=%t\n", d.DID, d.Name, d.RoomName, d.Model, d.Online)
	}
	return 0
}

func runCameraList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("camera-list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	jsonOut := fs.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	_, client, code := loadAuthorizedClient("camera-list", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cameras, err := fetchCameras(ctx, client)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, cameras)
		return 0
	}
	for _, did := range sortedDeviceIDs(cameras) {
		c := cameras[did]
		fmt.Fprintf(stdout, "- %s  did=%s  model=%s  online=%t\n", cameraDisplayName(c), c.DID, c.Model, c.Online)
	}
	return 0
}

func runCameraInfo(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("camera-info", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	did := fs.String("did", "", "camera did")
	name := fs.String("name", "", "camera name, for example 客厅")
	jsonOut := fs.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	_, client, code := loadAuthorizedClient("camera-info", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cameras, err := fetchCameras(ctx, client)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	camera, err := selectCamera(cameras, *did, *name)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, camera)
		return 0
	}
	fmt.Fprintf(stdout, "did=%s\nname=%s\nroom=%s\nhome=%s\nmodel=%s\nonline=%t\n", camera.DID, camera.Name, camera.RoomName, camera.HomeName, camera.Model, camera.Online)
	if camera.LocalIP != "" {
		fmt.Fprintf(stdout, "local_ip=%s\n", camera.LocalIP)
	}
	if camera.FWVersion != "" {
		fmt.Fprintf(stdout, "fw_version=%s\n", camera.FWVersion)
	}
	return 0
}

func runCameraBridge(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("camera-bridge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	did := fs.String("did", "", "camera did")
	name := fs.String("name", "", "camera name, for example 客厅")
	rtspBase := fs.String("rtsp-base", "", "go2rtc RTSP base URL, e.g. rtsp://host:8554")
	streamName := fs.String("stream-name", "", "custom RTSP stream name")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	_, client, code := loadAuthorizedClient("camera-bridge", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cameras, err := fetchCameras(ctx, client)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	camera, err := selectCamera(cameras, *did, *name)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	stream := *streamName
	if stream == "" {
		stream = "camera-" + camera.DID
	}
	rtspURL := strings.TrimRight(*rtspBase, "/") + "/" + stream
	fmt.Fprintf(stdout, "camera=%s\n", cameraDisplayName(camera))
	fmt.Fprintf(stdout, "did=%s\n", camera.DID)
	fmt.Fprintf(stdout, "model=%s\n", camera.Model)
	fmt.Fprintf(stdout, "rtsp_url=%s\n", rtspURL)
	fmt.Fprintln(stdout, "")
	fmt.Fprintln(stdout, "micam env:")
	fmt.Fprintf(stdout, "CAMERA_ID=%s\n", camera.DID)
	fmt.Fprintf(stdout, "RTSP_URL=%s\n", rtspURL)
	fmt.Fprintln(stdout, "VIDEO_CODEC=hevc")
	fmt.Fprintln(stdout, "STREAM_CHANNEL=0")
	return 0
}

func runCameraLive(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("camera-live", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	did := fs.String("did", "", "camera did")
	name := fs.String("name", "", "camera name")
	rtspBaseFlag := fs.String("rtsp-base", "", "go2rtc RTSP base URL override")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	cfg, client, code := loadAuthorizedClient("camera-live", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cameras, err := fetchCameras(ctx, client)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	camera, err := selectCamera(cameras, *did, *name)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	rtspBase := resolveRTSPBase(*rtspBaseFlag, cfg)
	if rtspBase == "" {
		fmt.Fprintln(stderr, "live: rtsp_base not configured; set it with: config set --rtsp-base rtsp://host:8554")
		return 1
	}
	streamURL := strings.TrimRight(rtspBase, "/") + "/camera-" + camera.DID
	fmt.Fprintf(stdout, "camera=%s\ndid=%s\nrtsp_url=%s\n\n", camera.Name, camera.DID, streamURL)
	fmt.Fprintln(stdout, "Open with:")
	fmt.Fprintf(stdout, "  ffplay -rtsp_transport tcp -i '%s'\n", streamURL)
	fmt.Fprintf(stdout, "  mpv '%s'\n", streamURL)
	fmt.Fprintf(stdout, "  vlc '%s'\n", streamURL)
	return 0
}

func runCameraSnapshot(args []string, stdout, stderr io.Writer) int {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		fmt.Fprintln(stderr, "snapshot requires ffmpeg; install it with: sudo apt install ffmpeg")
		return 1
	}
	fs := flag.NewFlagSet("camera-snapshot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	did := fs.String("did", "", "camera did")
	name := fs.String("name", "", "camera name")
	rtspBaseFlag := fs.String("rtsp-base", "", "go2rtc RTSP base URL override")
	output := fs.String("output", "", "output JPEG path")
	resolution := fs.String("resolution", "", "scale output, e.g. 1280x720")
	quality := fs.Int("quality", 2, "JPEG quality (1=best, 31=worst)")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	cfg, client, code := loadAuthorizedClient("camera-snapshot", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cameras, err := fetchCameras(ctx, client)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	camera, err := selectCamera(cameras, *did, *name)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	rtspBase := resolveRTSPBase(*rtspBaseFlag, cfg)
	if rtspBase == "" {
		fmt.Fprintln(stderr, "snapshot: rtsp_base not configured; set it with: config set --rtsp-base rtsp://host:8554")
		return 1
	}
	streamURL := strings.TrimRight(rtspBase, "/") + "/camera-" + camera.DID
	outPath := *output
	if outPath == "" {
		outPath = "/tmp/xiaomi-camera-" + camera.DID + ".jpg"
	}
	ffmpegArgs := []string{
		"-y",
		"-rtsp_transport", "tcp",
		"-i", streamURL,
		"-frames:v", "1",
		"-q:v", fmt.Sprintf("%d", *quality),
	}
	if *resolution != "" {
		ffmpegArgs = append(ffmpegArgs, "-vf", "scale="+*resolution)
	}
	ffmpegArgs = append(ffmpegArgs, outPath)
	cmd := exec.CommandContext(ctx, "ffmpeg", ffmpegArgs...)
	logs, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(stderr, "snapshot failed: %v\n%s\n", err, strings.TrimSpace(string(logs)))
		return 1
	}
	fmt.Fprintln(stdout, outPath)
	return 0
}

func runSetProp(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("set-prop", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	did := fs.String("did", "", "device did")
	name := fs.String("name", "", "device name")
	room := fs.String("room", "", "room name")
	model := fs.String("model", "", "device model")
	home := fs.String("home", "", "home name")
	first := fs.Bool("first", false, "pick the first match if filters are ambiguous")
	share := fs.Bool("share", true, "include shared homes")
	siid := fs.Int("siid", 0, "service iid")
	piid := fs.Int("piid", 0, "property iid")
	value := fs.String("value", "", "JSON value, for example true, 100, \"auto\"")
	lan := fs.Bool("lan", false, "send command over LAN instead of cloud")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	cfg, client, code := loadAuthorizedClient("set-prop", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	if *siid == 0 || *piid == 0 || *value == "" {
		fmt.Fprintln(stderr, "set-prop: selector plus --siid --piid --value are required")
		return 2
	}
	var parsed interface{}
	if err := json.Unmarshal([]byte(*value), &parsed); err != nil {
		fmt.Fprintf(stderr, "set-prop: invalid JSON value: %v\n", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sel := deviceSelector{did: did, name: name, room: room, model: model, home: home, first: first, share: share}
	var result map[string]interface{}
	if *lan {
		device, err := resolveDeviceFromCache(cfg, sel)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		lanDev, err := buildLANDevice(device)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		result, err = miot.LANSetProp(ctx, lanDev, *siid, *piid, parsed)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		device, err := resolveDeviceFromCloud(ctx, client, sel)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		result, err = client.SetProp(ctx, miot.SetPropertyParam{
			DID:   device.DID,
			SIID:  *siid,
			PIID:  *piid,
			Value: parsed,
		})
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	writeResultMap(stdout, result)
	return 0
}

func runAction(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("action", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	did := fs.String("did", "", "device did")
	name := fs.String("name", "", "device name")
	room := fs.String("room", "", "room name")
	model := fs.String("model", "", "device model")
	home := fs.String("home", "", "home name")
	first := fs.Bool("first", false, "pick the first match if filters are ambiguous")
	share := fs.Bool("share", true, "include shared homes")
	siid := fs.Int("siid", 0, "service iid")
	aiid := fs.Int("aiid", 0, "action iid")
	inRaw := fs.String("in", "[]", "JSON array input")
	lan := fs.Bool("lan", false, "send command over LAN instead of cloud")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	cfg, client, code := loadAuthorizedClient("action", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	if *siid == 0 || *aiid == 0 {
		fmt.Fprintln(stderr, "action: selector plus --siid --aiid are required")
		return 2
	}
	var in []interface{}
	if err := json.Unmarshal([]byte(*inRaw), &in); err != nil {
		fmt.Fprintf(stderr, "action: invalid JSON array: %v\n", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sel := deviceSelector{did: did, name: name, room: room, model: model, home: home, first: first, share: share}
	var result map[string]interface{}
	if *lan {
		device, err := resolveDeviceFromCache(cfg, sel)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		lanDev, err := buildLANDevice(device)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		result, err = miot.LANAction(ctx, lanDev, *siid, *aiid, in)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		device, err := resolveDeviceFromCloud(ctx, client, sel)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		result, err = client.Action(ctx, miot.ActionParam{
			DID:  device.DID,
			SIID: *siid,
			AIID: *aiid,
			In:   in,
		})
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	writeResultMap(stdout, result)
	return 0
}

func runConfig(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", miot.DefaultConfigPath(), "config file")
	jsonOut := fs.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	cfg, err := miot.LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, cfg)
		return 0
	}
	fmt.Fprintf(stdout, "region=%s\nuuid=%s\nredirect_uri=%s\n", cfg.Region, cfg.UUID, cfg.RedirectURI)
	if cfg.RTSPBase != "" {
		fmt.Fprintf(stdout, "rtsp_base=%s\n", cfg.RTSPBase)
	}
	if cfg.OAuth != nil {
		fmt.Fprintf(stdout, "authorized=true\nexpires_ts=%d\n", cfg.OAuth.ExpiresTS)
		if cfg.OAuth.UserInfo != nil {
			fmt.Fprintf(stdout, "uid=%s\nnickname=%s\n", cfg.OAuth.UserInfo.UID, cfg.OAuth.UserInfo.Nickname)
		}
	} else {
		fmt.Fprintln(stdout, "authorized=false")
	}
	return 0
}

func fetchCameras(ctx context.Context, client *miot.Client) (map[string]miot.DeviceInfo, error) {
	devices, err := client.GetDevices(ctx, true)
	if err != nil {
		return nil, err
	}
	cameras := map[string]miot.DeviceInfo{}
	for did, device := range devices {
		if looksLikeCamera(device.Model) {
			cameras[did] = device
		}
	}
	return cameras, nil
}

func selectCamera(cameras map[string]miot.DeviceInfo, did, name string) (miot.DeviceInfo, error) {
	if did != "" {
		camera, ok := cameras[did]
		if !ok {
			return miot.DeviceInfo{}, fmt.Errorf("camera not found: did=%s", did)
		}
		return camera, nil
	}
	if name == "" {
		return miot.DeviceInfo{}, errors.New("provide --did or --name")
	}
	var matches []miot.DeviceInfo
	needle := strings.TrimSpace(name)
	for _, camera := range cameras {
		if camera.Name == needle || cameraDisplayName(camera) == needle {
			matches = append(matches, camera)
		}
	}
	if len(matches) == 0 {
		return miot.DeviceInfo{}, fmt.Errorf("camera not found: name=%s", needle)
	}
	if len(matches) > 1 {
		return miot.DeviceInfo{}, fmt.Errorf("camera name is ambiguous: %s", needle)
	}
	return matches[0], nil
}

func loadClient(cfgPath, region, redirectURI string) (*miot.Config, *miot.Client, error) {
	cfg, err := miot.LoadConfig(cfgPath)
	if err != nil {
		return nil, nil, err
	}
	if region != "" {
		cfg.Region = region
	}
	if redirectURI != "" {
		cfg.RedirectURI = redirectURI
	}
	client, err := miot.NewClient(cfg)
	if err != nil {
		return nil, nil, err
	}
	return cfg, client, nil
}

func addAuthorizedClientFlags(fs *flag.FlagSet) (cfgPath, region, redirectURI *string) {
	cfgPath = fs.String("config", miot.DefaultConfigPath(), "config file")
	region = fs.String("region", "", "region override")
	redirectURI = fs.String("redirect-uri", "", "redirect URI override")
	return cfgPath, region, redirectURI
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func parseFlagSet(fs *flag.FlagSet, args []string) (bool, int) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return false, 0
		}
		return false, 2
	}
	return true, 0
}

func loadAuthorizedClient(command, cfgPath, region, redirectURI string, stderr io.Writer) (*miot.Config, *miot.Client, int) {
	cfg, client, err := loadClient(cfgPath, region, redirectURI)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, nil, 1
	}
	if cfg.OAuth == nil || cfg.OAuth.AccessToken == "" {
		fmt.Fprintf(stderr, "%s: not authorized yet; run auth-url then auth-finish\n", command)
		return nil, nil, 1
	}
	if cfg.OAuth.RefreshToken != "" && cfg.OAuth.ExpiresTS > 0 && time.Now().Unix() >= cfg.OAuth.ExpiresTS {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		info, err := client.RefreshToken(ctx, cfg.OAuth.RefreshToken)
		if err != nil {
			fmt.Fprintf(stderr, "%s: refresh token failed: %v\n", command, err)
			return nil, nil, 1
		}
		if info.UserInfo == nil {
			info.UserInfo = cfg.OAuth.UserInfo
		}
		cfg.OAuth = info
		if err := miot.SaveConfig(cfgPath, cfg); err != nil {
			fmt.Fprintf(stderr, "%s: save refreshed token: %v\n", command, err)
			return nil, nil, 1
		}
	}
	return cfg, client, 0
}

func extractGlobalFlags(args []string) ([]string, bool) {
	filtered := make([]string, 0, len(args))
	jsonErrors := strings.EqualFold(os.Getenv("XIAOMI_HOME_JSON_ERRORS"), "1")
	for _, arg := range args {
		if arg == "--json-errors" {
			jsonErrors = true
			continue
		}
		filtered = append(filtered, arg)
	}
	return filtered, jsonErrors
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func resolveAuthInput(callback, code, state string) (string, string, error) {
	if code != "" {
		return code, state, nil
	}
	if callback == "" {
		return "", "", errors.New("auth-finish: provide --callback or --code/--state")
	}
	if strings.HasPrefix(callback, "http://") || strings.HasPrefix(callback, "https://") {
		u, err := url.Parse(callback)
		if err != nil {
			return "", "", err
		}
		return u.Query().Get("code"), u.Query().Get("state"), nil
	}
	decoded, err := base64.StdEncoding.DecodeString(callback)
	if err == nil {
		var payload struct {
			Code  string `json:"code"`
			State string `json:"state"`
		}
		if err := json.Unmarshal(decoded, &payload); err == nil && payload.Code != "" {
			return payload.Code, payload.State, nil
		}
	}
	return "", "", errors.New("auth-finish: callback is neither a URL nor a valid base64 code/state payload")
}

func resolveRTSPBase(flagValue string, cfg *miot.Config) string {
	if flagValue != "" {
		return flagValue
	}
	if cfg != nil && cfg.RTSPBase != "" {
		return cfg.RTSPBase
	}
	return ""
}

func writeJSON(w io.Writer, v interface{}) {
	data, _ := json.MarshalIndent(v, "", "  ")
	_, _ = w.Write(append(data, '\n'))
}

func writeResultMap(w io.Writer, m map[string]interface{}) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "%s=%v\n", k, m[k])
	}
}

func writeResultSlice(w io.Writer, results []map[string]interface{}) {
	for i, m := range results {
		if i > 0 {
			fmt.Fprintln(w)
		}
		writeResultMap(w, m)
	}
}

func looksLikeCamera(model string) bool {
	model = strings.ToLower(model)
	return strings.Contains(model, ".camera.") || strings.HasPrefix(model, "camera.") || strings.Contains(model, "c500")
}

func cameraDisplayName(device miot.DeviceInfo) string {
	if strings.TrimSpace(device.Name) != "" {
		return device.Name
	}
	if strings.TrimSpace(device.RoomName) != "" {
		return device.RoomName
	}
	return device.DID
}

func sortedHomeIDs(homes map[string]miot.HomeInfo) []string {
	out := make([]string, 0, len(homes))
	for id := range homes {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func sortedRoomIDs(rooms map[string]miot.RoomInfo) []string {
	out := make([]string, 0, len(rooms))
	for id := range rooms {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func sortedDeviceIDs(devices map[string]miot.DeviceInfo) []string {
	out := make([]string, 0, len(devices))
	for id := range devices {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
