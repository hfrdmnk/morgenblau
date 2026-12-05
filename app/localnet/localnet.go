package localnet

import (
	"errors"
	"fmt"

	"go.laravel.com/config"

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

type loopback struct {
	origin string
	port   int
}

func parseLoopback(raw string) (loopback, error) {
	origin, port, err := safehttp.LoopbackOrigin(raw)
	if err != nil {
		return loopback{}, errors.New("isn't a plain HTTP loopback origin with a port")
	}
	return loopback{origin, port}, nil
}

func Load(env *config.Env) (*Network, error) {
	if env.String("APP_ENV", "") != "local" {
		return nil, nil
	}
	plc := env.Value("PLC_URL", loopback{}, parseLoopback)
	if plc.port == 0 {
		return nil, nil
	}
	pds := env.Value("ATPROTO_PDS", loopback{}, parseLoopback)
	if pds.port == 0 {
		return nil, errors.New("ATPROTO_PDS must be a loopback origin beside PLC_URL")
	}
	n := &Network{PLC: plc.origin, PDS: pds.origin, Ports: []int{plc.port, pds.port}}
	if fixture := env.Value("FEED_FIXTURE_ORIGIN", loopback{}, parseLoopback); fixture.port != 0 {
		n.FixtureOrigin, n.FeedFixture = fixture.origin, fixture.port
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
