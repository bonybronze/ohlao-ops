package channel

import (
	"context"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

// ConnectorAccess is shared by collectors and authenticated channel operations.
// Provider-specific credentials and login backoff remain owned by Service.
type ConnectorAccess interface {
	Resolve(context.Context, *storage.Channel) (*connector.Channel, error)
	ApplyHTTPConfig(any)
	ApplyProxy(connector.Connector, *connector.Channel)
	EnsureSession(context.Context, *storage.Channel, *connector.Channel, connector.Connector) (*connector.AuthSession, error)
}

// PrepareConnector performs no login, so optional capabilities can be checked
// before contacting a provider that does not support the requested operation.
func PrepareConnector(ctx context.Context, access ConnectorAccess, c *storage.Channel) (*connector.Channel, connector.Connector, error) {
	conn, err := connector.For(connector.ChannelType(c.Type))
	if err != nil {
		return nil, nil, err
	}
	resolved, err := access.Resolve(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	access.ApplyHTTPConfig(conn)
	access.ApplyProxy(conn, resolved)
	return resolved, conn, nil
}

func PrepareSession(ctx context.Context, access ConnectorAccess, c *storage.Channel) (*connector.Channel, connector.Connector, *connector.AuthSession, error) {
	resolved, conn, err := PrepareConnector(ctx, access, c)
	if err != nil {
		return nil, nil, nil, err
	}
	session, err := access.EnsureSession(ctx, c, resolved, conn)
	if err != nil {
		return nil, nil, nil, err
	}
	return resolved, conn, session, nil
}
