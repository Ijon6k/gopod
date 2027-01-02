package schedules

import "errors"

var (
	ErrNotFound = errors.New("schedule not found")
	ErrBadInput = errors.New("invalid schedule request")
)

const (
	DefaultTimeoutSec = 60
	MinTimeoutSec     = 5
	MaxTimeoutSec     = 600
	MaxOutputBytes    = 4096
)

// Schedule represents a recurring non-interactive command execution inside a service container.
type Schedule struct {
	ID            string   `json:"id"`
	ServiceID     string   `json:"serviceId"`
	ProjectID     string   `json:"projectId"`
	ContainerName string   `json:"containerName"`
	Name          string   `json:"name"`
	Cron          string   `json:"cron"`
	Argv          []string `json:"argv"`
	TimeoutSec    int      `json:"timeoutSec"`
	Enabled       bool     `json:"enabled"`
	LastRunAt     *string  `json:"lastRunAt,omitempty"`
	LastExitCode  *int     `json:"lastExitCode,omitempty"`
	LastStatus    string   `json:"lastStatus"`
	LastOutput    string   `json:"lastOutput"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
}

// CreateRequest defines fields accepted when creating a service schedule.
type CreateRequest struct {
	ContainerName string   `json:"containerName"`
	Name          string   `json:"name"`
	Cron          string   `json:"cron"`
	Argv          []string `json:"argv"`
	TimeoutSec    int      `json:"timeoutSec"`
	Enabled       *bool    `json:"enabled"`
}

// UpdateRequest defines fields accepted when updating a service schedule.
type UpdateRequest struct {
	ContainerName *string   `json:"containerName"`
	Name          *string   `json:"name"`
	Cron          *string   `json:"cron"`
	Argv          *[]string `json:"argv"`
	TimeoutSec    *int      `json:"timeoutSec"`
	Enabled       *bool     `json:"enabled"`
}

// RunResult summarizes a single execution of a scheduled command.
type RunResult struct {
	ScheduleID string `json:"scheduleId"`
	Container  string `json:"container"`
	Status     string `json:"status"`
	ExitCode   int    `json:"exitCode"`
	Output     string `json:"output"`
	DurationMs int64  `json:"durationMs"`
	TimedOut   bool   `json:"timedOut"`
	Truncated  bool   `json:"truncated"`
	RanAt      string `json:"ranAt"`
}
