package validate

import (
	"errors"
	"fmt"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/steadybit/discovery-kit/go/discovery_kit_api"
	"github.com/steadybit/discovery-kit/go/discovery_kit_test/client"
)

// DefaultNotReadyTimeout is how long ValidateEndpointReferences waits, in total, for discoveries that answer "not ready".
const DefaultNotReadyTimeout = time.Minute

type options struct {
	notReadyTimeout  time.Duration
	notReadyInterval time.Duration
}

// Option configures ValidateEndpointReferences.
type Option func(*options)

// WithNotReadyTimeout sets how long to wait, in total, for discoveries that answer "not ready" (default
// DefaultNotReadyTimeout). Raise it for an extension whose first scan takes longer in the test environment.
func WithNotReadyTimeout(timeout time.Duration) Option {
	return func(o *options) { o.notReadyTimeout = timeout }
}

// WithNotReadyInterval sets how often a discovery that answers "not ready" is called again (default one second).
func WithNotReadyInterval(interval time.Duration) Option {
	return func(o *options) { o.notReadyInterval = interval }
}

// ValidateEndpointReferences calls every endpoint the discovery index at path references and validates each response
// against the discovery API schema. A discover endpoint answering with the "not ready" response of the discovery API
// (see client.ErrDiscoveryNotReady), as a discovery does while its first scan after the extension started is still
// running, is called again until it answers with its result, which is then validated. A discovery that is still not
// ready when the timeout (WithNotReadyTimeout) has passed fails the validation.
func ValidateEndpointReferences(path string, restyClient *resty.Client, opts ...Option) error {
	o := options{notReadyTimeout: DefaultNotReadyTimeout, notReadyInterval: time.Second}
	for _, opt := range opts {
		opt(&o)
	}
	// One deadline for all discoveries: the extension runs their first scans at the same time.
	deadline := time.Now().Add(o.notReadyTimeout)

	c := client.NewDiscoveryClient(path, restyClient)
	var allErr []error

	list, err := c.ListDiscoveries()
	if err != nil {
		allErr = append(allErr, err)
	}

	for _, discovery := range list.Discoveries {
		description, err := c.DescribeDiscovery(discovery)
		if err == nil {
			if err = discoverWhenReady(c, description.Discover, deadline, o.notReadyInterval); err != nil {
				allErr = append(allErr, err)
			}
		} else {
			allErr = append(allErr, err)
		}
	}

	for _, rule := range list.TargetEnrichmentRules {
		_, err := c.DescribeEnrichmentRule(rule)
		if err != nil {
			allErr = append(allErr, err)
		}
	}

	for _, target := range list.TargetTypes {
		_, err := c.DescribeTarget(target)
		if err != nil {
			allErr = append(allErr, err)
		}
	}

	for _, attribute := range list.TargetAttributes {
		_, err := c.DescribeAttributes(attribute)
		if err != nil {
			allErr = append(allErr, err)
		}
	}

	for _, rules := range list.TargetEnrichmentRules {
		_, err := c.DescribeEnrichmentRule(rules)
		if err != nil {
			allErr = append(allErr, err)
		}
	}

	return errors.Join(allErr...)
}

func discoverWhenReady(c client.DiscoveryAPI, ref discovery_kit_api.DescribingEndpointReferenceWithCallInterval, deadline time.Time, interval time.Duration) error {
	for {
		_, err := c.Discover(ref)
		if !errors.Is(err, client.ErrDiscoveryNotReady) {
			return err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return fmt.Errorf("%w: still not ready when the timeout passed, raise it with WithNotReadyTimeout if its first scan takes longer", err)
		}
		// Never sleep past the deadline, so the last call happens at the deadline and not up to an interval before it.
		time.Sleep(min(interval, remaining))
	}
}
