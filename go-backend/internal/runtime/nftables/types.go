package nftables

const (
	ModeAgent    = "agent"
	ModeNftables = "nftables"

	StatusPending = "pending"
	StatusApplied = "applied"
	StatusError   = "error"

	CounterDirectionDNAT       = "dnat"
	CounterDirectionToTarget   = "to-target"
	CounterDirectionFromTarget = "from-target"
)

type Target struct {
	Host string
	Port int
}

type Rule struct {
	ForwardID  int64
	InPort     int
	BindIP     string
	TargetHost string
	TargetPort int
	Protocols  []string
}

type NodePlan struct {
	NodeID int64
	Rules  []Rule
}

type SSHConfig struct {
	Host       string
	Port       int
	Username   string
	AuthType   string
	Password   string
	PrivateKey string
	Passphrase string
	SudoMode   string
	// HostKey is the node's SSH host public key in authorized_keys format as
	// recorded on the first connection; empty means not yet recorded.
	HostKey string
	// OnHostKey is called with the presented host key when HostKey is empty so
	// the caller can persist it (trust on first use). Nil means do not persist.
	OnHostKey func(key string) error
}

type ApplyResult struct {
	NodeID int64
	Script string
	Hashes map[int64]string
}
