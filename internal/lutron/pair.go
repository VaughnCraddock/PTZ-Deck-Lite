package lutron

import (
	"context"
	"errors"
	"net"
	"slices"
	"time"

	"github.com/duncanite/go-lutron/caseta"
	"github.com/duncanite/go-lutron/leap"
	"github.com/grandcat/zeroconf"
)

func Discover(parent context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	resolver, err := zeroconf.NewResolver(zeroconf.SelectIPTraffic(zeroconf.IPv4))
	if err != nil {
		return nil, err
	}
	entries := make(chan *zeroconf.ServiceEntry)
	if err = resolver.Browse(ctx, caseta.Service, "local.", entries); err != nil {
		return nil, err
	}
	addresses := []string{}
	for e := range entries {
		for _, ip := range e.AddrIPv4 {
			addr := ip.String()
			if validAddress(addr) && !slices.Contains(addresses, addr) {
				addresses = append(addresses, addr)
			}
		}
	}
	return addresses, nil
}

func (c *Controller) Pair(address string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.cfg.Enabled {
		return errors.New("enable Lutron first")
	}
	if c.status.Pairing {
		return errors.New("pairing already in progress")
	}
	if !validAddress(address) {
		return errors.New("enter a local IPv4 address")
	}
	if c.cancel != nil {
		c.cancel()
	}
	c.bridge = nil
	c.status = Status{Enabled: true, Address: address, Pairing: true, Message: "Contacting hub…"}
	c.session, c.cancel = context.WithCancel(context.Background())
	go c.pair(c.session, address)
	return nil
}

func (c *Controller) pair(parent context.Context, address string) {
	ctx, stop := context.WithTimeout(parent, 2*time.Minute)
	defer stop()
	creds, err := bond(ctx, address, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if ctx.Err() == nil {
			c.status.Message = "Press the small black button on the back of the hub once."
		}
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	if parent.Err() != nil {
		return
	}
	if err == nil {
		err = c.save(config{true, address, creds})
	}
	// Keep the last working bond when a replacement fails.
	c.restart()
	if err != nil {
		c.status.Message = "Pairing failed. Check the address and try again. " + err.Error()
	}
}

func bond(ctx context.Context, address string, ready func()) (*leap.Credentials, error) {
	dialer, err := leap.Dialer(leap.CasetaApp())
	if err != nil {
		return nil, err
	}
	dial, stop := context.WithTimeout(ctx, 8*time.Second)
	conn, err := leap.DialTLS(dial, net.JoinHostPort(address, leap.PairingPort), dialer)
	stop()
	if err != nil {
		return nil, err
	}
	return completePairing(ctx, conn, address, ready)
}

// leap.Pair owns and closes the pairing connection. Verify the new identity
// on the normal control port before replacing an existing bond.
func completePairing(ctx context.Context, conn net.Conn, address string, ready func()) (*leap.Credentials, error) {
	creds, err := leap.Pair(ctx, conn, "PTZ Deck Lite", ready)
	if err != nil {
		return nil, err
	}
	verify, done := context.WithTimeout(ctx, 8*time.Second)
	defer done()
	b, err := caseta.Open(verify, address, creds)
	if err != nil {
		return nil, err
	}
	defer b.Close()
	_, err = b.Ping(verify)
	return creds, err
}
