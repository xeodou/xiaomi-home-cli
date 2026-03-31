package miot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	miotSpecBaseURL = "https://miot-spec.org"
)

type SpecValueRange struct {
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	Step float64 `json:"step"`
}

type SpecValueItem struct {
	Value       interface{} `json:"value"`
	Description string      `json:"description"`
}

type SpecProperty struct {
	IID         int             `json:"iid"`
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Format      string          `json:"format,omitempty"`
	Access      []string        `json:"access,omitempty"`
	Unit        string          `json:"unit,omitempty"`
	ValueRange  *SpecValueRange `json:"value_range,omitempty"`
	ValueList   []SpecValueItem `json:"value_list,omitempty"`
}

type SpecAction struct {
	IID         int    `json:"iid"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	In          []int  `json:"in,omitempty"`
	Out         []int  `json:"out,omitempty"`
}

type SpecEvent struct {
	IID         int    `json:"iid"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Arguments   []int  `json:"arguments,omitempty"`
}

type SpecService struct {
	IID         int            `json:"iid"`
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Properties  []SpecProperty `json:"properties,omitempty"`
	Actions     []SpecAction   `json:"actions,omitempty"`
	Events      []SpecEvent    `json:"events,omitempty"`
}

type SpecInstance struct {
	Type        string        `json:"type"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Model       string        `json:"model,omitempty"`
	Services    []SpecService `json:"services"`
}

func ResolveURNByModel(ctx context.Context, httpClient *http.Client, model string) (string, error) {
	if strings.TrimSpace(model) == "" {
		return "", errors.New("model is required")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultRequestTimeout}
	}
	u, err := url.Parse(miotSpecBaseURL + "/internal/urn-by-model-version")
	if err != nil {
		return "", err
	}
	query := u.Query()
	query.Set("model", model)
	query.Set("version", "0")
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("resolve urn failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var payload struct {
		URN string `json:"urn"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", err
	}
	if payload.URN == "" {
		return "", fmt.Errorf("resolve urn returned empty payload: %s", strings.TrimSpace(string(body)))
	}
	return payload.URN, nil
}

func FetchSpec(ctx context.Context, httpClient *http.Client, urn string) (*SpecInstance, map[string]interface{}, error) {
	if strings.TrimSpace(urn) == "" {
		return nil, nil, errors.New("urn is required")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultRequestTimeout}
	}
	u, err := url.Parse(miotSpecBaseURL + "/miot-spec-v2/instance")
	if err != nil {
		return nil, nil, err
	}
	query := u.Query()
	query.Set("type", urn)
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("fetch spec failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var raw map[string]interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, nil, err
	}
	spec, err := parseSpecInstance(raw)
	if err != nil {
		return nil, raw, err
	}
	return spec, raw, nil
}

func parseSpecInstance(raw map[string]interface{}) (*SpecInstance, error) {
	typeValue := stringFromAny(raw["type"])
	desc := stringFromAny(raw["description"])
	if typeValue == "" {
		return nil, errors.New("spec payload missing type")
	}
	name := ""
	if parts := strings.Split(typeValue, ":"); len(parts) > 3 {
		name = parts[3]
	}
	spec := &SpecInstance{
		Type:        typeValue,
		Name:        name,
		Description: desc,
		Services:    []SpecService{},
	}
	if model := stringFromAny(raw["model"]); model != "" {
		spec.Model = model
	}
	services, _ := raw["services"].([]interface{})
	for _, serviceRaw := range services {
		serviceMap, ok := serviceRaw.(map[string]interface{})
		if !ok {
			continue
		}
		serviceType := stringFromAny(serviceMap["type"])
		service := SpecService{
			IID:         int(int64FromAny(serviceMap["iid"])),
			Type:        serviceType,
			Name:        specTypeName(serviceType),
			Description: stringFromAny(serviceMap["description"]),
		}
		properties, _ := serviceMap["properties"].([]interface{})
		for _, propertyRaw := range properties {
			propertyMap, ok := propertyRaw.(map[string]interface{})
			if !ok {
				continue
			}
			property := SpecProperty{
				IID:         int(int64FromAny(propertyMap["iid"])),
				Type:        stringFromAny(propertyMap["type"]),
				Name:        specTypeName(stringFromAny(propertyMap["type"])),
				Description: stringFromAny(propertyMap["description"]),
				Format:      stringFromAny(propertyMap["format"]),
				Access:      stringSliceFromAny(propertyMap["access"]),
				Unit:        stringFromAny(propertyMap["unit"]),
			}
			if vr, ok := propertyMap["value-range"].([]interface{}); ok && len(vr) >= 3 {
				property.ValueRange = &SpecValueRange{
					Min:  float64FromAny(vr[0]),
					Max:  float64FromAny(vr[1]),
					Step: float64FromAny(vr[2]),
				}
			}
			if vl, ok := propertyMap["value-list"].([]interface{}); ok {
				property.ValueList = make([]SpecValueItem, 0, len(vl))
				for _, itemRaw := range vl {
					itemMap, ok := itemRaw.(map[string]interface{})
					if !ok {
						continue
					}
					property.ValueList = append(property.ValueList, SpecValueItem{
						Value:       itemMap["value"],
						Description: stringFromAny(itemMap["description"]),
					})
				}
			}
			service.Properties = append(service.Properties, property)
		}
		actions, _ := serviceMap["actions"].([]interface{})
		for _, actionRaw := range actions {
			actionMap, ok := actionRaw.(map[string]interface{})
			if !ok {
				continue
			}
			service.Actions = append(service.Actions, SpecAction{
				IID:         int(int64FromAny(actionMap["iid"])),
				Type:        stringFromAny(actionMap["type"]),
				Name:        specTypeName(stringFromAny(actionMap["type"])),
				Description: stringFromAny(actionMap["description"]),
				In:          intSliceFromAny(actionMap["in"]),
				Out:         intSliceFromAny(actionMap["out"]),
			})
		}
		events, _ := serviceMap["events"].([]interface{})
		for _, eventRaw := range events {
			eventMap, ok := eventRaw.(map[string]interface{})
			if !ok {
				continue
			}
			service.Events = append(service.Events, SpecEvent{
				IID:         int(int64FromAny(eventMap["iid"])),
				Type:        stringFromAny(eventMap["type"]),
				Name:        specTypeName(stringFromAny(eventMap["type"])),
				Description: stringFromAny(eventMap["description"]),
				Arguments:   intSliceFromAny(eventMap["arguments"]),
			})
		}
		spec.Services = append(spec.Services, service)
	}
	return spec, nil
}

func specTypeName(typeValue string) string {
	parts := strings.Split(typeValue, ":")
	if len(parts) > 3 {
		return parts[3]
	}
	return typeValue
}

func float64FromAny(v interface{}) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		var n json.Number = json.Number(x)
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}
