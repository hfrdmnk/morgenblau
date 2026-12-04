package localnet

import (
	"fmt"

	"app/atsession"
	"app/fetcher"
	"app/safehttp"
)

type Network struct {
	PLC, PDS      string
	Ports         []int
	FeedFixture   int
	FixtureOrigin string
}

func Load(getenv func(string) string) (*Network, error) {
	if getenv("APP_ENV") != "local" || getenv("PLC_URL") == "" {
		return nil, nil
	}
	plc, plcPort, err := safehttp.LoopbackOrigin(getenv("PLC_URL"))
	if err != nil {
		return nil, fmt.Errorf("PLC_URL: %w", err)
	}
	pds, pdsPort, err := safehttp.LoopbackOrigin(getenv("ATPROTO_PDS"))
	if err != nil {
		return nil, fmt.Errorf("ATPROTO_PDS beside PLC_URL: %w", err)
	}
	n := &Network{PLC: plc, PDS: pds, Ports: []int{plcPort, pdsPort}}
	if raw := getenv("FEED_FIXTURE_ORIGIN"); raw != "" {
		n.FixtureOrigin, n.FeedFixture, err = safehttp.LoopbackOrigin(raw)
		if err != nil {
			return nil, fmt.Errorf("FEED_FIXTURE_ORIGIN: %w", err)
		}
		n.Ports = append(n.Ports, n.FeedFixture)
	}
	return n, nil
}

func (n *Network) SafeHTTPOptions() []safehttp.Option {
	if n == nil {
		return nil
	}
	return []safehttp.Option{safehttp.WithAllowLoopbackPorts(n.Ports...)}
}

func (n *Network) FeedFetchOptions() []fetcher.Option {
	if n == nil || n.FeedFixture == 0 {
		return nil
	}
	return []fetcher.Option{fetcher.WithSafeHTTPOptions(safehttp.WithAllowLoopbackPorts(n.FeedFixture))}
}

func (n *Network) YouTubeOrigin() string {
	if n == nil || n.FixtureOrigin == "" {
		return "https://www.youtube.com"
	}
	return n.FixtureOrigin
}

func (n *Network) CheckDevPDS(dev *atsession.DevConfig) error {
	if dev == nil {
		return nil
	}
	_, port, err := safehttp.LoopbackOrigin(dev.PDS)
	if err != nil {
		return nil
	}
	if n != nil {
		if _, localPort, _ := safehttp.LoopbackOrigin(n.PDS); port == localPort {
			return nil
		}
	}
	return fmt.Errorf("ATPROTO_PDS %s is plain HTTP on loopback, which the server reaches only as the PDS beside PLC_URL", dev.PDS)
}
