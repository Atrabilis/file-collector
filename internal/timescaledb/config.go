package timescaledb

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/atamostec/file-collector/internal/config"
)

type ConnectionConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	Database string
	Schema   string
	Table    string
	SSLMode  string
}

func ResolveOutput(output config.Output) (*ConnectionConfig, error) {
	switch output.Type {
	case "timescaledb":
		c := output.TimescaleDB
		return resolveConnection(connectionFields{
			host: c.Host, hostEnv: c.HostEnv, port: c.Port, portEnv: c.PortEnv,
			user: c.User, userEnv: c.UserEnv, password: c.Password, passwordEnv: c.PasswordEnv,
			database: c.Database, databaseEnv: c.DatabaseEnv,
			schema: c.Schema, table: c.Table, sslmode: c.SSLMode,
		})
	case "postgres_readings":
		c := output.PostgresReadings
		return resolveConnection(connectionFields{
			host: c.Host, hostEnv: c.HostEnv, port: c.Port, portEnv: c.PortEnv,
			user: c.User, userEnv: c.UserEnv, password: c.Password, passwordEnv: c.PasswordEnv,
			database: c.Database, databaseEnv: c.DatabaseEnv,
			schema: c.Schema, table: c.Table, sslmode: c.SSLMode,
		})
	default:
		return nil, fmt.Errorf("unsupported output type %q", output.Type)
	}
}

// connectionFields are the connection settings every PostgreSQL output has:
// each value given directly or through an environment variable.
type connectionFields struct {
	host, hostEnv         string
	port                  int
	portEnv               string
	user, userEnv         string
	password, passwordEnv string
	database, databaseEnv string
	schema, table         string
	sslmode               string
}

func resolveConnection(f connectionFields) (*ConnectionConfig, error) {
	host, err := firstNonEmpty(f.host, f.hostEnv)
	if err != nil {
		return nil, fmt.Errorf("resolve host: %w", err)
	}
	user, err := firstNonEmpty(f.user, f.userEnv)
	if err != nil {
		return nil, fmt.Errorf("resolve user: %w", err)
	}
	password, err := firstNonEmpty(f.password, f.passwordEnv)
	if err != nil {
		return nil, fmt.Errorf("resolve password: %w", err)
	}
	database, err := firstNonEmpty(f.database, f.databaseEnv)
	if err != nil {
		return nil, fmt.Errorf("resolve database: %w", err)
	}
	port, err := resolvePort(f.port, f.portEnv)
	if err != nil {
		return nil, fmt.Errorf("resolve port: %w", err)
	}

	sslmode := strings.TrimSpace(f.sslmode)
	if sslmode == "" {
		sslmode = "disable"
	}

	return &ConnectionConfig{
		Host:     host,
		Port:     port,
		User:     user,
		Password: password,
		Database: database,
		Schema:   f.schema,
		Table:    f.table,
		SSLMode:  sslmode,
	}, nil
}

func (c ConnectionConfig) DSN() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%d/%s?sslmode=%s",
		url.QueryEscape(c.User),
		url.QueryEscape(c.Password),
		c.Host,
		c.Port,
		url.PathEscape(c.Database),
		url.QueryEscape(c.SSLMode),
	)
}

func (c ConnectionConfig) RedactedDSN() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%d/%s?sslmode=%s",
		url.QueryEscape(c.User),
		"***",
		c.Host,
		c.Port,
		url.PathEscape(c.Database),
		url.QueryEscape(c.SSLMode),
	)
}

func firstNonEmpty(value, envName string) (string, error) {
	if strings.TrimSpace(value) != "" {
		return value, nil
	}
	if strings.TrimSpace(envName) == "" {
		return "", fmt.Errorf("no value or env configured")
	}
	resolved := strings.TrimSpace(os.Getenv(envName))
	if resolved == "" {
		return "", fmt.Errorf("environment variable %q is empty", envName)
	}
	return resolved, nil
}

func resolvePort(value int, envName string) (int, error) {
	if value > 0 {
		return value, nil
	}
	if strings.TrimSpace(envName) == "" {
		return 0, fmt.Errorf("no value or env configured")
	}
	raw := strings.TrimSpace(os.Getenv(envName))
	if raw == "" {
		return 0, fmt.Errorf("environment variable %q is empty", envName)
	}
	port, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid port in %q: %w", envName, err)
	}
	if port <= 0 {
		return 0, fmt.Errorf("port from %q must be positive", envName)
	}
	return port, nil
}
