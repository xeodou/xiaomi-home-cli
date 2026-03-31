package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"xiaomi-home-cli/internal/miot"
)

type deviceSelector struct {
	did     *string
	name    *string
	room    *string
	model   *string
	home    *string
	first   *bool
	share   *bool
	jsonOut *bool
}

func addDeviceSelectorFlags(fs *flag.FlagSet, defaultJSON bool, defaultShare bool) deviceSelector {
	return deviceSelector{
		did:     fs.String("did", "", "device did"),
		name:    fs.String("name", "", "device name"),
		room:    fs.String("room", "", "room name"),
		model:   fs.String("model", "", "device model"),
		home:    fs.String("home", "", "home name"),
		first:   fs.Bool("first", false, "pick the first match if filters are ambiguous"),
		share:   fs.Bool("share", defaultShare, "include shared homes"),
		jsonOut: fs.Bool("json", defaultJSON, "print JSON"),
	}
}

func runDeviceInfo(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("device-info", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	selector := addDeviceSelectorFlags(fs, false, true)
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	_, client, code := loadAuthorizedClient("device-info", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	devices, err := client.GetDevices(ctx, *selector.share)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	device, err := resolveDevice(devices, selector)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *selector.jsonOut {
		writeJSON(stdout, device)
		return 0
	}
	fmt.Fprintf(stdout, "did=%s\nname=%s\nroom=%s\nhome=%s\nmodel=%s\nonline=%t\n", device.DID, device.Name, device.RoomName, device.HomeName, device.Model, device.Online)
	return 0
}

func runGetProp(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("get-prop", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	selector := addDeviceSelectorFlags(fs, false, true)
	siid := fs.Int("siid", 0, "service iid")
	piid := fs.Int("piid", 0, "property iid")
	lan := fs.Bool("lan", false, "send command over LAN instead of cloud")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	if *siid == 0 || *piid == 0 {
		fmt.Fprintln(stderr, "get-prop: --siid and --piid are required")
		return 2
	}
	cfg, client, code := loadAuthorizedClient("get-prop", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var result map[string]interface{}
	if *lan {
		device, err := resolveDeviceFromCache(cfg, selector)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		lanDev, err := buildLANDevice(device)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		result, err = miot.LANGetProp(ctx, lanDev, *siid, *piid)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		device, err := resolveDeviceFromCloud(ctx, client, selector)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		result, err = client.GetProp(ctx, miot.GetPropertyParam{
			DID:  device.DID,
			SIID: *siid,
			PIID: *piid,
		})
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	if *selector.jsonOut {
		writeJSON(stdout, result)
		return 0
	}
	writeResultMap(stdout, result)
	return 0
}

func runGetProps(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("get-props", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	selector := addDeviceSelectorFlags(fs, false, true)
	props := fs.String("props", "", "comma-separated siid.piid entries for a selected device")
	paramsRaw := fs.String("params", "", "JSON array of get-props params")
	paramsFile := fs.String("params-file", "", "path to JSON array of get-props params")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	params, err := resolveGetPropParams(*paramsRaw, *paramsFile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	_, client, code := loadAuthorizedClient("get-props", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if len(params) == 0 {
		if strings.TrimSpace(*props) == "" {
			fmt.Fprintln(stderr, "get-props: provide --params/--params-file or --props")
			return 2
		}
		device, err := resolveDeviceFromCloud(ctx, client, selector)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		params, err = parsePropListForDevice(device.DID, *props)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	result, err := client.GetProps(ctx, params)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *selector.jsonOut {
		writeJSON(stdout, result)
		return 0
	}
	writeResultSlice(stdout, result)
	return 0
}

func runSetProps(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("set-props", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	jsonOut := fs.Bool("json", false, "print JSON")
	paramsRaw := fs.String("params", "", "JSON array of set-props params")
	paramsFile := fs.String("params-file", "", "path to JSON array of set-props params")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	params, err := resolveSetPropParams(*paramsRaw, *paramsFile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if len(params) == 0 {
		fmt.Fprintln(stderr, "set-props: provide --params or --params-file")
		return 2
	}
	_, client, code := loadAuthorizedClient("set-props", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := client.SetProps(ctx, params)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, result)
		return 0
	}
	writeResultSlice(stdout, result)
	return 0
}

func runActions(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("actions", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	jsonOut := fs.Bool("json", false, "print JSON")
	paramsRaw := fs.String("params", "", "JSON array of action params")
	paramsFile := fs.String("params-file", "", "path to JSON array of action params")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	params, err := resolveActionParams(*paramsRaw, *paramsFile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if len(params) == 0 {
		fmt.Fprintln(stderr, "actions: provide --params or --params-file")
		return 2
	}
	_, client, code := loadAuthorizedClient("actions", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := client.Actions(ctx, params)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, result)
		return 0
	}
	writeResultSlice(stdout, result)
	return 0
}

func runScenes(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scenes", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	jsonOut := fs.Bool("json", false, "print JSON")
	share := fs.Bool("share", true, "include shared homes")
	home := fs.String("home", "", "home name filter")
	room := fs.String("room", "", "room name filter")
	name := fs.String("name", "", "scene name filter")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	_, client, code := loadAuthorizedClient("scenes", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	scenes, err := client.GetScenes(ctx, *share)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	filtered := filterScenes(scenes, *home, *room, *name)
	if *jsonOut {
		writeJSON(stdout, filtered)
		return 0
	}
	for _, sceneID := range sortedSceneIDs(filtered) {
		scene := filtered[sceneID]
		fmt.Fprintf(stdout, "- %s  scene_id=%s  home=%s  room=%s\n", scene.SceneName, scene.SceneID, scene.HomeName, scene.RoomName)
	}
	return 0
}

func runSceneRun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scene-run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	sceneID := fs.String("id", "", "scene id")
	name := fs.String("name", "", "scene name")
	home := fs.String("home", "", "home name filter")
	room := fs.String("room", "", "room name filter")
	first := fs.Bool("first", false, "pick the first match if filters are ambiguous")
	share := fs.Bool("share", true, "include shared homes")
	jsonOut := fs.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	_, client, code := loadAuthorizedClient("scene-run", *cfgPath, *region, *redirectURI, stderr)
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	scenes, err := client.GetScenes(ctx, *share)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	scene, err := resolveScene(scenes, *sceneID, *name, *home, *room, *first)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ok, err := client.RunScene(ctx, scene)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, map[string]interface{}{
			"ok":       ok,
			"scene_id": scene.SceneID,
			"scene":    scene.SceneName,
			"home":     scene.HomeName,
			"room":     scene.RoomName,
		})
		return 0
	}
	fmt.Fprintf(stdout, "ok=%t  scene=%s  scene_id=%s  home=%s  room=%s\n", ok, scene.SceneName, scene.SceneID, scene.HomeName, scene.RoomName)
	return 0
}

func runSpec(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("spec", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, region, redirectURI := addAuthorizedClientFlags(fs)
	selector := addDeviceSelectorFlags(fs, false, true)
	urn := fs.String("urn", "", "miot spec urn")
	raw := fs.Bool("raw", false, "print raw spec payload")
	refresh := fs.Bool("force-refresh", false, "fetch from miot-spec.org and update cache")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	finalURN := strings.TrimSpace(*urn)
	modelHint := strings.TrimSpace(*selector.model)
	var cfg *miot.Config
	if finalURN == "" {
		if modelHint == "" {
			var client *miot.Client
			var code int
			cfg, client, code = loadAuthorizedClient("spec", *cfgPath, *region, *redirectURI, stderr)
			if code != 0 {
				return code
			}
			device, err := resolveDeviceFromCloud(ctx, client, selector)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			modelHint = device.Model
			finalURN = device.URN
		}
		if finalURN == "" && modelHint != "" {
			var err error
			finalURN, err = miot.ResolveURNByModel(ctx, nil, modelHint)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
		}
	}
	if finalURN == "" {
		fmt.Fprintln(stderr, "spec: provide --urn, --model, or a resolvable device selector")
		return 2
	}

	// Load config for cache if not already loaded
	if cfg == nil {
		var err error
		cfg, err = miot.LoadConfig(*cfgPath)
		if err != nil {
			cfg = &miot.Config{}
		}
	}

	// Try cache first (keyed by model)
	cacheKey := modelHint
	if cacheKey == "" {
		cacheKey = finalURN
	}
	var spec *miot.SpecInstance
	var rawPayload map[string]interface{}
	if !*refresh && !*raw && cfg.Specs != nil {
		if cached, ok := cfg.Specs[cacheKey]; ok {
			spec = &cached
		}
	}
	if spec == nil {
		var err error
		spec, rawPayload, err = miot.FetchSpec(ctx, nil, finalURN)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if modelHint != "" {
			spec.Model = modelHint
		}
		// Cache it
		if cfg.Specs == nil {
			cfg.Specs = map[string]miot.SpecInstance{}
		}
		cfg.Specs[cacheKey] = *spec
		if err := miot.SaveConfig(*cfgPath, cfg); err != nil {
			fmt.Fprintf(stderr, "save spec cache: %v\n", err)
		}
	}

	if *raw {
		if rawPayload == nil {
			// Need to fetch raw since we served from cache
			var err error
			_, rawPayload, err = miot.FetchSpec(ctx, nil, finalURN)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
		}
		writeJSON(stdout, rawPayload)
		return 0
	}
	if *selector.jsonOut {
		writeJSON(stdout, spec)
		return 0
	}
	if spec.Model != "" {
		fmt.Fprintf(stdout, "model=%s\n", spec.Model)
	}
	fmt.Fprintf(stdout, "type=%s\nname=%s\ndescription=%s\n\n", spec.Type, spec.Name, spec.Description)
	for _, svc := range spec.Services {
		fmt.Fprintf(stdout, "service %d: %s (%s)\n", svc.IID, svc.Description, svc.Name)
		for _, prop := range svc.Properties {
			access := strings.Join(prop.Access, ",")
			line := fmt.Sprintf("  prop %d.%d: %s (%s)  format=%s  access=[%s]", svc.IID, prop.IID, prop.Description, prop.Name, prop.Format, access)
			if prop.Unit != "" {
				line += "  unit=" + prop.Unit
			}
			if prop.ValueRange != nil {
				line += fmt.Sprintf("  range=[%.0f,%.0f,%.0f]", prop.ValueRange.Min, prop.ValueRange.Max, prop.ValueRange.Step)
			}
			if len(prop.ValueList) > 0 {
				vals := make([]string, 0, len(prop.ValueList))
				for _, v := range prop.ValueList {
					vals = append(vals, fmt.Sprintf("%v=%s", v.Value, v.Description))
				}
				line += "  values={" + strings.Join(vals, ", ") + "}"
			}
			fmt.Fprintln(stdout, line)
		}
		for _, act := range svc.Actions {
			fmt.Fprintf(stdout, "  action %d.%d: %s (%s)\n", svc.IID, act.IID, act.Description, act.Name)
		}
		for _, evt := range svc.Events {
			fmt.Fprintf(stdout, "  event %d.%d: %s (%s)\n", svc.IID, evt.IID, evt.Description, evt.Name)
		}
	}
	return 0
}

func runLANScan(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lan-scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "print JSON")
	timeout := fs.Duration("timeout", 3*time.Second, "scan timeout")
	if ok, code := parseFlagSet(fs, args); !ok {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	devices, err := miot.ScanLAN(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, devices)
		return 0
	}
	ids := make([]string, 0, len(devices))
	for did := range devices {
		ids = append(ids, did)
	}
	sort.Strings(ids)
	for _, did := range ids {
		device := devices[did]
		fmt.Fprintf(stdout, "- did=%s  ip=%s\n", device.DID, device.IP)
	}
	return 0
}

func buildLANDevice(device miot.DeviceInfo) (miot.LANDevice, error) {
	if device.Token == "" {
		return miot.LANDevice{}, fmt.Errorf("device %s has no token (not owned or token hidden)", device.DID)
	}
	token, err := miot.ParseDeviceToken(device.Token)
	if err != nil {
		return miot.LANDevice{}, err
	}
	ip := device.LocalIP
	if ip == "" {
		return miot.LANDevice{}, fmt.Errorf("device %s has no local_ip; run 'device list --force-refresh' first", device.DID)
	}
	var did uint32
	fmt.Sscanf(device.DID, "%d", &did)
	return miot.LANDevice{DID: did, IP: ip, Token: token}, nil
}

func resolveDeviceFromCache(cfg *miot.Config, selector deviceSelector) (miot.DeviceInfo, error) {
	if cfg.Devices == nil || len(cfg.Devices) == 0 {
		return miot.DeviceInfo{}, errors.New("no cached devices; run 'device list --force-refresh' first")
	}
	return resolveDevice(cfg.Devices, selector)
}

func resolveDeviceFromCloud(ctx context.Context, client *miot.Client, selector deviceSelector) (miot.DeviceInfo, error) {
	devices, err := client.GetDevices(ctx, *selector.share)
	if err != nil {
		return miot.DeviceInfo{}, err
	}
	return resolveDevice(devices, selector)
}

func resolveDevice(devices map[string]miot.DeviceInfo, selector deviceSelector) (miot.DeviceInfo, error) {
	if selector.did != nil && strings.TrimSpace(*selector.did) != "" {
		device, ok := devices[strings.TrimSpace(*selector.did)]
		if !ok {
			return miot.DeviceInfo{}, fmt.Errorf("device not found: did=%s", strings.TrimSpace(*selector.did))
		}
		return device, nil
	}
	if selector.name == nil && selector.room == nil && selector.model == nil && selector.home == nil {
		return miot.DeviceInfo{}, errors.New("device selector is missing")
	}
	var matches []miot.DeviceInfo
	for _, device := range devices {
		if selector.name != nil && strings.TrimSpace(*selector.name) != "" && !equalFoldTrim(device.Name, *selector.name) {
			continue
		}
		if selector.room != nil && strings.TrimSpace(*selector.room) != "" && !equalFoldTrim(device.RoomName, *selector.room) {
			continue
		}
		if selector.model != nil && strings.TrimSpace(*selector.model) != "" && !equalFoldTrim(device.Model, *selector.model) {
			continue
		}
		if selector.home != nil && strings.TrimSpace(*selector.home) != "" && !equalFoldTrim(device.HomeName, *selector.home) {
			continue
		}
		matches = append(matches, device)
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].DID < matches[j].DID
	})
	if len(matches) == 0 {
		return miot.DeviceInfo{}, errors.New("device not found for the provided selector")
	}
	if len(matches) > 1 && (selector.first == nil || !*selector.first) {
		return miot.DeviceInfo{}, fmt.Errorf("device selector is ambiguous: %s", joinDeviceCandidates(matches))
	}
	return matches[0], nil
}

func resolveScene(scenes map[string]miot.SceneInfo, sceneID, name, home, room string, first bool) (miot.SceneInfo, error) {
	if strings.TrimSpace(sceneID) != "" {
		scene, ok := scenes[strings.TrimSpace(sceneID)]
		if !ok {
			return miot.SceneInfo{}, fmt.Errorf("scene not found: id=%s", strings.TrimSpace(sceneID))
		}
		return scene, nil
	}
	if strings.TrimSpace(name) == "" {
		return miot.SceneInfo{}, errors.New("scene-run: provide --id or --name")
	}
	filtered := filterScenes(scenes, home, room, name)
	ids := sortedSceneIDs(filtered)
	if len(ids) == 0 {
		return miot.SceneInfo{}, fmt.Errorf("scene not found: name=%s", strings.TrimSpace(name))
	}
	if len(ids) > 1 && !first {
		candidates := make([]string, 0, len(ids))
		for _, id := range ids {
			scene := filtered[id]
			candidates = append(candidates, fmt.Sprintf("%s(%s/%s/%s)", scene.SceneName, scene.SceneID, scene.HomeName, scene.RoomName))
		}
		return miot.SceneInfo{}, fmt.Errorf("scene selector is ambiguous: %s", strings.Join(candidates, ", "))
	}
	return filtered[ids[0]], nil
}

func filterScenes(scenes map[string]miot.SceneInfo, home, room, name string) map[string]miot.SceneInfo {
	filtered := map[string]miot.SceneInfo{}
	for sceneID, scene := range scenes {
		if strings.TrimSpace(home) != "" && !equalFoldTrim(scene.HomeName, home) {
			continue
		}
		if strings.TrimSpace(room) != "" && !equalFoldTrim(scene.RoomName, room) {
			continue
		}
		if strings.TrimSpace(name) != "" && !equalFoldTrim(scene.SceneName, name) {
			continue
		}
		filtered[sceneID] = scene
	}
	return filtered
}

func sortedSceneIDs(scenes map[string]miot.SceneInfo) []string {
	out := make([]string, 0, len(scenes))
	for id := range scenes {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func joinDeviceCandidates(devices []miot.DeviceInfo) string {
	candidates := make([]string, 0, len(devices))
	for _, device := range devices {
		candidates = append(candidates, fmt.Sprintf("%s(%s/%s/%s)", device.Name, device.DID, device.HomeName, device.RoomName))
	}
	return strings.Join(candidates, ", ")
}

func equalFoldTrim(left, right string) bool {
	return strings.EqualFold(strings.TrimSpace(left), strings.TrimSpace(right))
}

func resolveGetPropParams(paramsRaw, paramsFile string) ([]miot.GetPropertyParam, error) {
	if strings.TrimSpace(paramsRaw) == "" && strings.TrimSpace(paramsFile) == "" {
		return nil, nil
	}
	data, err := loadJSONInput(paramsRaw, paramsFile)
	if err != nil {
		return nil, err
	}
	var params []miot.GetPropertyParam
	if err := json.Unmarshal(data, &params); err != nil {
		return nil, fmt.Errorf("get-props: invalid params JSON: %w", err)
	}
	return params, nil
}

func resolveSetPropParams(paramsRaw, paramsFile string) ([]miot.SetPropertyParam, error) {
	data, err := loadJSONInput(paramsRaw, paramsFile)
	if err != nil {
		return nil, err
	}
	var params []miot.SetPropertyParam
	if err := json.Unmarshal(data, &params); err != nil {
		return nil, fmt.Errorf("set-props: invalid params JSON: %w", err)
	}
	return params, nil
}

func resolveActionParams(paramsRaw, paramsFile string) ([]miot.ActionParam, error) {
	data, err := loadJSONInput(paramsRaw, paramsFile)
	if err != nil {
		return nil, err
	}
	var params []miot.ActionParam
	if err := json.Unmarshal(data, &params); err != nil {
		return nil, fmt.Errorf("actions: invalid params JSON: %w", err)
	}
	return params, nil
}

func loadJSONInput(raw, path string) ([]byte, error) {
	if strings.TrimSpace(raw) != "" && strings.TrimSpace(path) != "" {
		return nil, errors.New("provide either inline JSON or a params file, not both")
	}
	if strings.TrimSpace(raw) != "" {
		return []byte(raw), nil
	}
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func parsePropListForDevice(did, raw string) ([]miot.GetPropertyParam, error) {
	parts := strings.Split(raw, ",")
	params := make([]miot.GetPropertyParam, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		spec := strings.Split(part, ".")
		if len(spec) != 2 {
			return nil, fmt.Errorf("invalid property selector: %s", part)
		}
		siid, err := strconv.Atoi(spec[0])
		if err != nil {
			return nil, fmt.Errorf("invalid siid in %s: %w", part, err)
		}
		piid, err := strconv.Atoi(spec[1])
		if err != nil {
			return nil, fmt.Errorf("invalid piid in %s: %w", part, err)
		}
		params = append(params, miot.GetPropertyParam{
			DID:  did,
			SIID: siid,
			PIID: piid,
		})
	}
	return params, nil
}
