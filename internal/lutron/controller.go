// Package lutron owns the local Caséta connection and its machine-local bond.
package lutron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/duncanite/go-lutron/caseta"
	"github.com/duncanite/go-lutron/leap"
)

type config struct {
	Enabled     bool
	Address     string
	Credentials *leap.Credentials
}

type Light struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	On   *bool  `json:"on"`
}

type Status struct {
	Enabled   bool    `json:"enabled"`
	Address   string  `json:"address"`
	Connected bool    `json:"connected"`
	Pairing   bool    `json:"pairing"`
	Message   string  `json:"message"`
	Lights    []Light `json:"lights"`
}

type Controller struct {
	mu       sync.Mutex
	commands sync.Mutex
	path     string
	cfg      config
	status   Status
	session  context.Context
	cancel   context.CancelFunc
	bridge   *caseta.Bridge
	changed  func()
}

func (c *Controller) Start(path string, changed func()) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.path, c.changed = path, changed
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	plain, err := unprotect(data)
	if err != nil {
		return err
	}
	var cfg config
	if err = json.Unmarshal(plain, &cfg); err != nil {
		return err
	}
	c.cfg = cfg
	c.restart()
	return nil
}

func (c *Controller) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	c.bridge = nil
}

func (c *Controller) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.status
	s.Lights = slices.Clone(s.Lights)
	return s
}

func (c *Controller) save(cfg config) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	data, err := protect(raw)
	if err != nil {
		return err
	}
	if err = writePrivate(c.path, data); err != nil {
		return err
	}
	c.cfg = cfg
	return nil
}

func (c *Controller) Enable(enabled bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := c.cfg
	cfg.Enabled = enabled
	if err := c.save(cfg); err != nil {
		return err
	}
	c.restart()
	return nil
}

func validAddress(address string) bool {
	ip, err := netip.ParseAddr(address)
	return err == nil && ip.Is4() && (ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// restart is called with mu held. Old sessions cannot publish after cancellation.
func (c *Controller) restart() {
	if c.cancel != nil {
		c.cancel()
	}
	c.bridge = nil
	cfg := c.cfg
	c.status = Status{Enabled: cfg.Enabled, Address: cfg.Address}
	if !cfg.Enabled {
		return
	}
	if cfg.Credentials == nil || !validAddress(cfg.Address) {
		c.status.Message = "Find your hub or enter its local IPv4 address."
		return
	}
	c.status.Message = "Connecting…"
	c.session, c.cancel = context.WithCancel(context.Background())
	go c.run(c.session, cfg)
}

func (c *Controller) run(ctx context.Context, cfg config) {
	for ctx.Err() == nil {
		dial, stop := context.WithTimeout(ctx, 8*time.Second)
		b, err := caseta.Open(dial, cfg.Address, cfg.Credentials)
		stop()
		if err == nil {
			c.watch(ctx, b)
			b.Close()
		}
		c.mu.Lock()
		if ctx.Err() != nil {
			c.mu.Unlock()
			return
		}
		c.bridge = nil
		c.status.Connected = false
		c.status.Message = "Disconnected. Retrying automatically…"
		c.mu.Unlock()
		c.changed()
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func deviceLights(d caseta.Device) []Light {
	switch d.DeviceType {
	// The DVRF-5NS reports DivaSmartSwitch, even when sold as a Claro switch.
	case "DivaSmartSwitch", "WallSwitch", "OutdoorPlugInSwitch", "PlugInSwitch", "WallDimmer", "PlugInDimmer", "InWallSwitch", "InWallDimmer":
	default:
		return nil
	}
	name := strings.Join(d.FullyQualifiedName, " / ")
	if name == "" {
		name = d.Name
	}
	var result []Light
	for _, z := range d.LocalZones {
		if id := z.ID(); id != "" {
			result = append(result, Light{ID: id, Name: name})
		}
	}
	return result
}

func updateLevel(lights []Light, z caseta.ZoneStatus) bool {
	if z.Level == nil {
		return false
	}
	for i, l := range lights {
		if l.ID == z.Zone.ID() {
			on := *z.Level > 0
			if l.On != nil && *l.On == on {
				return false
			}
			lights[i].On = &on
			return true
		}
	}
	return false
}

func (c *Controller) watch(parent context.Context, b *caseta.Bridge) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// Detect a silent hub or network loss even when nobody presses a key.
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				ping, stop := context.WithTimeout(ctx, 5*time.Second)
				_, err := b.Ping(ping)
				stop()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	var lights []Light
	settled := false
	_ = b.Watch(ctx, func(event caseta.Event) {
		redraw := false
		c.mu.Lock()
		if ctx.Err() == nil {
			switch e := event.(type) {
			case caseta.Device:
				lights = append(lights, deviceLights(e)...)
			case caseta.ZoneStatus:
				redraw = updateLevel(lights, e) && settled
			case caseta.Settled:
				settled = true
				c.bridge = b
				c.status.Connected = true
				c.status.Lights = lights
				c.status.Message = fmt.Sprintf("Connected · %d lights", len(lights))
				redraw = true
			}
		}
		c.mu.Unlock()
		if redraw {
			c.changed()
		}
	})
}

func (c *Controller) Command(id, action string) error {
	c.commands.Lock()
	defer c.commands.Unlock()
	c.mu.Lock()
	b, session := c.bridge, c.session
	enabled := c.status.Enabled
	known := slices.ContainsFunc(c.status.Lights, func(l Light) bool { return l.ID == id })
	c.mu.Unlock()
	if !enabled {
		return errors.New("Lutron is disabled")
	}
	if b == nil {
		return errors.New("Lutron hub disconnected")
	}
	if !known {
		return errors.New("select a configured Lutron light")
	}
	ctx, stop := context.WithTimeout(session, 4*time.Second)
	defer stop()
	level := 0
	switch action {
	case "lutron-on":
		level = 100
	case "lutron-off":
	case "lutron-toggle":
		z, err := b.Zone(ctx, id)
		if err != nil {
			return err
		}
		if z.Level == nil {
			return errors.New("unknown switch state")
		}
		if *z.Level == 0 {
			level = 100
		}
	default:
		return errors.New("unknown Lutron action")
	}
	return b.SetLevel(ctx, id, level, 0)
}
