// SPDX-License-Identifier: MIT

package notify

import (
	"encoding/json"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/mqtt"
)

// entity ist ein Eintrag für die Home-Assistant-Discovery.
type entity struct {
	component string // sensor, binary_sensor, button, number, event
	id        string // Teil von unique_id und Topic
	cfg       map[string]any
}

// entities: das Gerät SFDockL in Home Assistant. Namen in der Sprache l (Schlüssel mq.e.<id>).
func entities() []entity {
	st := func(tpl string) map[string]any { return map[string]any{"value_template": tpl} }
	with := func(m map[string]any, kv ...any) map[string]any {
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	return []entity{
		{"sensor", "status", with(st("{{ value_json.status }}"), "icon", "mdi:download-network")},
		{"sensor", "speed", with(st("{{ (value_json.speed / 1000000) | round(2) }}"),
			"unit_of_measurement", "MB/s", "device_class", "data_rate", "state_class", "measurement")},
		{"sensor", "running", with(st("{{ value_json.running }}"), "state_class", "measurement", "icon", "mdi:download-multiple")},
		{"sensor", "queued", with(st("{{ value_json.queued }}"), "state_class", "measurement", "icon", "mdi:format-list-numbered")},
		{"sensor", "review", with(st("{{ value_json.review }}"), "state_class", "measurement", "icon", "mdi:help-rhombus-outline")},
		// Zustand: alle laufenden Downloads (Home Assistant erlaubt höchstens 255 Zeichen), die Liste mit
		// Fortschritt, Geschwindigkeit und Restzeit je Download steht im Attribut downloads.
		{"sensor", "current", with(st("{% set d = value_json.downloads | default([]) %}{{ (d | map(attribute='name') | join(' · '))[:250] if d else '–' }}"),
			"icon", "mdi:file-download-outline", "json_attributes_topic", "~/state",
			"json_attributes_template", "{{ {'downloads': value_json.downloads | default([]), 'anzahl': (value_json.downloads | default([])) | count} | tojson }}")},
		{"sensor", "progress", with(st("{{ value_json.progress }}"), "unit_of_measurement", "%", "state_class", "measurement", "icon", "mdi:progress-download")},
		{"sensor", "free", with(st("{{ (value_json.free / 1000000000) | round(1) }}"),
			"unit_of_measurement", "GB", "device_class", "data_size", "state_class", "measurement", "icon", "mdi:harddisk")},
		{"binary_sensor", "paused", with(st("{{ 'ON' if value_json.status == 'paused' else 'OFF' }}"), "icon", "mdi:pause-circle-outline")},
		{"button", "pause", map[string]any{"command_topic": "~/cmd", "payload_press": "pause", "icon": "mdi:pause"}},
		{"button", "resume", map[string]any{"command_topic": "~/cmd", "payload_press": "resume", "icon": "mdi:play"}},
		{"number", "limit", with(st("{{ value_json.limit_kbs }}"), "command_topic", "~/limit/set",
			"min", 0, "max", 1000000, "step", 100, "mode", "box", "unit_of_measurement", "KB/s", "icon", "mdi:speedometer")},
		{"event", "event", map[string]any{"state_topic": "~/event", "event_types": []string{"done", "failed", "review", "watchlist"}, "icon": "mdi:bell-ring-outline"}},
	}
}

// discovery meldet das Gerät bei Home Assistant an (retained). Ist Discovery aus,
// werden frühere Einträge gelöscht (leere retained Nachricht).
func (s *Service) discovery(c *mqtt.Client, n config.Notify, set config.Settings) {
	node := nodeID(n.MQTTTopic)
	l := lang(set)
	device := map[string]any{
		"identifiers": []string{"sfdockl_" + node}, "name": "SFDockL",
		"manufacturer": "SFDockL", "model": "SFDL-Loader", "sw_version": s.version,
	}
	for _, e := range entities() {
		topic := n.DiscoveryPrefix + "/" + e.component + "/" + node + "/" + e.id + "/config"
		if !n.Discovery {
			_ = c.Publish(topic, nil, true)
			continue
		}
		cfg := map[string]any{
			"~":                  n.MQTTTopic,
			"name":               i18n.T(l, "mq.e."+e.id, nil),
			"unique_id":          "sfdockl_" + node + "_" + e.id,
			"availability_topic": "~/availability",
			"device":             device,
		}
		if e.component != "button" && e.component != "event" {
			cfg["state_topic"] = "~/state"
		}
		for k, v := range e.cfg {
			cfg[k] = v
		}
		b, _ := json.Marshal(cfg)
		_ = c.Publish(topic, b, true)
	}
}
