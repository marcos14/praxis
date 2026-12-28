package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Stage string

const (
	Analysis    Stage = "analysis"
	Development Stage = "development"
	Testing     Stage = "testing"
	Review      Stage = "review"
	Publish     Stage = "publish"
)

var vmImageName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// Windows reports whether stages and gates of this product run inside a Windows VM.
func (p Product) Windows() bool { return p.Platform == "windows" }

var AgentStages = []Stage{Analysis, Development, Testing, Review}

func ID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func Now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func IsStage(s Stage) bool {
	for _, v := range AgentStages {
		if s == v {
			return true
		}
	}
	return false
}

type Check struct {
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	// Paths limits the gate to demands that changed a file matching one of the patterns (the
	// same syntax as the test patterns). Empty: the gate always runs.
	Paths []string `json:"paths,omitempty"`
}

// Applies reports whether the gate runs for a demand that changed these files.
func (c Check) Applies(files []string) bool {
	if len(c.Paths) == 0 {
		return true
	}
	for _, f := range files {
		if TestPath(c.Paths, f) {
			return true
		}
	}
	return false
}

type Product struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	RepoURL      string `json:"repo_url"`
	BaseBranch   string `json:"base_branch"`
	TargetBranch string `json:"target_branch"`
	Provider     string `json:"provider"`
	ForgeURL     string `json:"forge_url"`
	Repository   string `json:"repository"`
	CredentialID string `json:"credential_id,omitempty"`
	RunnerImage  string `json:"runner_image"`
	Platform     string `json:"platform"`
	VMImage      string `json:"vm_image"`
	// SetupCommand prepares the Windows VM of every stage and gate (network credentials,
	// drive mappings) before the work starts; it runs with the test environment loaded.
	SetupCommand string `json:"setup_command"`
	// EnvironmentCheck is a command that says whether the test environment of the product can be
	// used now (the database answers, the system under test is there). It runs in the machine
	// of every stage before the agent starts, with the test environment loaded; when it fails
	// or does not end in EnvironmentCheckSeconds, no agent starts and the demand waits for the
	// next check (decision 86). Empty: nothing is checked.
	EnvironmentCheck        string           `json:"environment_check,omitempty"`
	EnvironmentCheckSeconds int              `json:"environment_check_seconds,omitempty"`
	Instructions            string           `json:"instructions"`
	StageHarness            map[Stage]string `json:"stage_harness"`
	Checks                  []Check          `json:"checks"`
	GateReuse               *GateReusePolicy `json:"gate_reuse,omitempty"`
	Health                  *HealthPolicy    `json:"health,omitempty"`
	TestPatterns            []string         `json:"test_patterns"`
	MaxConcurrent           int              `json:"max_concurrent"`
	MaxIterations           int              `json:"max_iterations"`
	// CostCycles and CostHours are the cost ceiling of a demand of the product (decision 97; cost.go):
	// cycles and hours of execution. Zero: the defaults, 12 and 24.
	CostCycles          int    `json:"cost_cycles,omitempty"`
	CostHours           int    `json:"cost_hours,omitempty"`
	StageTimeoutMinutes int    `json:"stage_timeout_minutes"`
	Enabled             bool   `json:"enabled"`
	CreatedAt           string `json:"created_at"`
	// TestEnv lists the names of the test environment variables; the values are one secret
	// (a JSON object) in the vault under TestEnvID and are never returned.
	TestEnv                 []string `json:"test_env"`
	TestEnvID               string   `json:"test_env_id,omitempty"`
	TestEnvironmentRevision string   `json:"test_environment_revision,omitempty"`
	// DatabaseProfiles is the authorized catalog; values remain in the vault. A
	// profile does not select an execution environment by itself.
	DatabaseProfiles []DatabaseProfile `json:"database_profiles,omitempty"`
	// Privacy is what the stages may reach beyond the registered environment (decision 109;
	// privacy.go); nil: nothing beyond it, as before. A save without it keeps the saved one.
	Privacy *Privacy `json:"privacy,omitempty"`
	// CardFlow is where the card of a demand goes in the boards of Azure DevOps at each moment of
	// the demand (decision 112; cardflow.go); nil: the card is never moved, as before. A save
	// without it keeps the saved one.
	CardFlow *CardFlow `json:"card_flow,omitempty"`
	// NotifyWebhookID is the vault ID of the product's webhook for notices (the URL holds the
	// key of the space and is never returned); empty: the installation default, if any.
	NotifyWebhookID string `json:"notify_webhook_id,omitempty"`
	// NotifyStates lists the NoticeKinds that send a notice; empty means all of them.
	NotifyStates []string `json:"notify_states,omitempty"`
	// Slug is the short, stable identifier of the product, unique in the installation
	// (lowercase, digits and hyphens): the folder of the product as a source of another one
	// (/fontes/<slug>). Generated from the name when empty.
	Slug string `json:"slug"`
	// ReferenceOnly marks a repository that only serves as a source of other products: it
	// receives no demand and needs no checks.
	ReferenceOnly bool `json:"reference_only,omitempty"`
	// Sources are the products the stages of this product's demands consult (source.go).
	Sources []Source `json:"sources,omitempty"`
	// Triage is the triage of the cards of the board of the product (triage.go); nil: none.
	Triage *TriageConfig `json:"triage,omitempty"`
	// AutoImport is the automatic import of the cards of a board as demands (decision 117;
	// refusal.go); nil: cards only come by a person. A save without it keeps the saved one.
	AutoImport *AutoImport `json:"auto_import,omitempty"`
	// Reach says whether the analysis may refuse a request the platform cannot develop and test
	// (decision 117; refusal.go); nil: it never refuses, as before. A save without it keeps the
	// saved one.
	Reach *Reach `json:"reach,omitempty"`
	// SharedResources are the resources outside the platform that the stages of development,
	// testing and review (with their gates) use, such as a database shared by every test
	// environment (resource.go). Empty: no limit besides MaxConcurrent.
	SharedResources []SharedResource `json:"shared_resources,omitempty"`
	// DemandEnvironment is how each demand gets an environment of data of its own, created from the
	// reference of the product (decision 101; demandenv.go); nil: the demands share the environment of
	// the product, as before.
	DemandEnvironment *DemandEnvSpec `json:"demand_environment,omitempty"`
	// Owner is the user responsible for the product (question.go): with one, each stop of a demand
	// becomes a question with a ladder; empty, every wait is "Sua vez" of whoever has the
	// permission, as before. OwnerBackup is the user called after the owner. Ladder sets the times
	// of the rungs (nil: the ones of the installation).
	Owner       string  `json:"owner,omitempty"`
	OwnerBackup string  `json:"owner_backup,omitempty"`
	Ladder      *Ladder `json:"ladder,omitempty"`
	// OwnerGone is the owner that left (user disabled or removed) while no other was chosen: the
	// registration shows it and the administrators see it in their news.
	OwnerGone *OwnerGone `json:"owner_gone,omitempty"`
	// AttemptsPerCause is how many stops by the same cause a demand of the product has before the
	// coordinator may only recommend an exit (ladder.go); zero: DefaultAttempts. From 2 to 5.
	AttemptsPerCause int `json:"attempts_per_cause,omitempty"`
	// Routes are the escalation routes of the authoring stages (analysis and development): the
	// ordered rungs of harness and model a stopped stage may move to (ladder.go, next_route). Empty:
	// no route, as before.
	Routes map[Stage][]RouteRung `json:"routes,omitempty"`
	// Trust is the level of trust of the coordinator in the product (trust.go), with who set it and when;
	// nil: TrustAuthorized, the rule of before. TrustCeilings are the ceilings of full trust; nil: the
	// defaults. Both change only through PUT /products/{id}/trust; a save of the product keeps them.
	Trust         *Trust         `json:"trust,omitempty"`
	TrustCeilings *TrustCeilings `json:"trust_ceilings,omitempty"`
	// WaitDeadlineDays is the deadline of a wait for a person, in working days (waitdeadline.go): a
	// stopped demand that waits that long for a decision is ended without conclusion. Zero: off, the
	// default. WaitDeadlineAt is when it was last set: a wait counts from it when it is later than the
	// stop. A save of the product keeps both unless the form sends them (wait_deadline: true).
	WaitDeadlineDays int    `json:"wait_deadline_days,omitempty"`
	WaitDeadlineAt   string `json:"wait_deadline_at,omitempty"`
}

// OwnerGone says who stopped being the owner of a product, and when.
type OwnerGone struct {
	Name string `json:"name"`
	At   string `json:"at"`
}

// Notices that are not a transition of one demand (decision 41, phase 0).
const (
	// NoticeAgentInvalid: an account was taken out of the draw because its credential is invalid.
	NoticeAgentInvalid = "agent_invalid"
	// NoticeStaleDigest: the daily summary of the failed or paused demands without activity.
	NoticeStaleDigest = "stale_digest"
	// NoticeTestDone: a demand of kind Test ended approved (testkind.go). Nobody is called: whoever
	// asked for the test learns that it ended, and whether tests were pushed to the branch.
	NoticeTestDone = "test_done"
	// NoticeCoordinatorLate: stops wait for the analysis of the coordinator longer than they should
	// (engine/health.go). It goes to the webhook of the installation and to the news of who manages
	// the coordinator, not to a product: it is no state a product chooses (NoticeKinds).
	NoticeCoordinatorLate = "coordinator_late"
	NoticeRoomReview      = "decision_review"
	// NoticePraxisFailure: the automatic re-entries of a stage ran out (decision 100). Like the
	// coordinator late, it goes to the webhook of the installation and to the news of who administers,
	// not to a product nor to the owner of the demand: it is no state a product chooses (NoticeKinds).
	NoticePraxisFailure = "praxis_failure"
)

// NoticeKinds are the transitions that leave a demand waiting for a human (engine.waitHuman), the
// ends of the triage of the cards of the board (decision 39) and, last, the notices of the accounts
// and of the old stops (decision 41), in the order the panel shows them; each one can send a notice.
var NoticeKinds = []string{PrerequisitesPending, AwaitingApproval, RuleBlocked, LinkPending, PreexistingPending, UnverifiablePending, "cycle_limit", "error", NoticeGivenUp, "pr_open", NoticeHumanCheck, NoticeTestDone, NoticeTriageReady, NoticeTriageFailed, NoticeAgentInvalid, NoticeStaleDigest, NoticeRoomReview}

// NoticeNames are the NoticeKinds in business language, in notices and in the panel.
var NoticeNames = map[string]string{PrerequisitesPending: "Pré-requisitos ausentes", AwaitingApproval: "Proposta aguardando aprovação", RuleBlocked: "Bloqueada: muda regra de negócio", LinkPending: "Aguardando decisão sobre demanda ligada", PreexistingPending: "Aguardando decisão sobre problema preexistente", UnverifiablePending: "Aguardando decisão sobre critério não verificável", NoticeHumanCheck: "PR/MR aberto: precisa de conferência e testes humanos", "cycle_limit": "Limite de ciclos ou impasse entre etapas", "error": "Falha", NoticeGivenUp: GivenUpName, "pr_open": "PR/MR aberto aguardando merge", NoticeTestDone: "Teste de card concluído", NoticeTriageReady: "Triagem: card aguardando decisão", NoticeTriageFailed: "Triagem de card falhou", NoticeAgentInvalid: "Conta com credencial inválida", NoticeStaleDigest: "Resumo diário de demandas paradas", NoticeCoordinatorLate: "Coordenador sem analisar paradas", NoticePraxisFailure: "Falha do Praxis", NoticeRoomReview: "Revisão de decisão aguardando resposta"}

type Agent struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Harness string  `json:"harness"`
	Model   string  `json:"model"`
	Roles   []Stage `json:"roles"`
	// RoleModels is the model of the harness for a role, when it differs from Model: an account may
	// coordinate with one model and develop with another. A role without an entry uses Model.
	RoleModels    map[Stage]string `json:"role_models,omitempty"`
	AuthMode      string           `json:"auth_mode"`
	CredentialID  string           `json:"credential_id,omitempty"`
	Enabled       bool             `json:"enabled"`
	CooldownUntil string           `json:"cooldown_until,omitempty"`
	LastError     string           `json:"last_error,omitempty"`
	CreatedAt     string           `json:"created_at"`
	// Quarantine takes the account out of the draw because its credential was refused. Unlike
	// CooldownUntil it never ends by itself: a person saves the credential again or reactivates it.
	Quarantine *AgentQuarantine `json:"quarantine,omitempty"`
}

// AgentQuarantine is why and since when an account is out of the draw.
type AgentQuarantine struct {
	Reason   string `json:"reason"`
	At       string `json:"at"`
	DemandID string `json:"demand_id,omitempty"` // the demand whose stage met the refusal; empty in a triage
}
type Demand struct {
	TestedInputs      *InputBinding            `json:"tested_inputs,omitempty"`
	ReviewedInputs    *InputBinding            `json:"reviewed_inputs,omitempty"`
	DatabaseSelection *DatabaseSelection       `json:"database_selection,omitempty"`
	Prerequisites     *PrerequisiteBlock       `json:"prerequisites,omitempty"`
	Supplements       []PrerequisiteSupplement `json:"supplements,omitempty"`
	// Items a person dismissed; they never come back as missing (decision of a person).
	DismissedPrerequisites []DismissedPrerequisite `json:"dismissed_prerequisites,omitempty"`
	// The canonical testing round whose exact exceptions/resolutions must remain valid.
	DecisionValidationRunID string           `json:"decision_validation_run_id,omitempty"`
	ID                      string           `json:"id"`
	ProductID               string           `json:"product_id"`
	Product                 Product          `json:"product"`
	Title                   string           `json:"title"`
	Description             string           `json:"description"`
	Acceptance              string           `json:"acceptance"`
	StageHarness            map[Stage]string `json:"stage_harness"`
	Status                  string           `json:"status"`
	Stage                   Stage            `json:"stage"`
	Iteration               int              `json:"iteration"`
	ExecutionBudget         ExecutionBudget  `json:"execution_budget,omitempty"`
	GateFeedback            []CheckFailure   `json:"gate_feedback,omitempty"`
	FindingsLedger          []Finding        `json:"findings_ledger,omitempty"`

	Checkpoint       *Checkpoint       `json:"checkpoint,omitempty"`
	CheckpointResult *CheckpointResult `json:"checkpoint_result,omitempty"`
	GitProvenance    *GitProvenance    `json:"git_provenance,omitempty"`
	ChangeScope      *ChangeScope      `json:"change_scope,omitempty"`
	ScopeDecisions   []ScopeDecision   `json:"scope_decisions,omitempty"`
	ScopeHold        bool              `json:"scope_hold,omitempty"`
	// EnvironmentWait: the stage did not start because the environment of the product did not
	// pass its check; the demand waits in the queue for the next one (decision 86).
	EnvironmentWait *EnvironmentWait `json:"environment_wait,omitempty"`

	Branch       string   `json:"branch"`
	BaseSHA      string   `json:"base_sha,omitempty"`
	TargetSHA    string   `json:"target_sha,omitempty"`
	CandidateSHA string   `json:"candidate_sha,omitempty"`
	TestedSHA    string   `json:"tested_sha,omitempty"`
	ReviewedSHA  string   `json:"reviewed_sha,omitempty"`
	Workspace    string   `json:"workspace,omitempty"`
	PRURL        string   `json:"pr_url,omitempty"`
	Error        string   `json:"error,omitempty"`
	Feedback     []string `json:"feedback"`
	Authors      []string `json:"authors"`
	Testers      []string `json:"testers"`
	Reviewers    []string `json:"reviewers"`
	CreatedAt    string   `json:"created_at"`
	UpdatedAt    string   `json:"updated_at"`
	RequestedBy  string   `json:"requested_by"`
	// Priority demands are scheduled before any other, in every column.
	Priority bool `json:"priority"`
	// Score is the score of the triage of the card the demand came from (triage.go), from 0 to
	// 100; zero: none. Among demands of the same column, the highest score is scheduled first.
	Score float64 `json:"score,omitempty"`
	// StartedAt is set when the scheduler first reserves an agent. Until then the
	// demand is in the backlog and humans may still edit the request.
	StartedAt string `json:"started_at,omitempty"`
	// CycleLimit marks a demand stopped by the rework limit; Feedback keeps the
	// pending findings so a human can grant more cycles.
	CycleLimit bool `json:"cycle_limit,omitempty"`
	// Cost is the spending of the demand against its cost ceiling (decision 97; cost.go), measured at
	// each step; nil before it and with it off. CostCeiling says it governs the demand at this step
	// and Arbitrate that a contested finding is arbitrated (decision 98), as the settings say.
	Cost        *CostState `json:"cost,omitempty"`
	CostCeiling bool       `json:"-"`
	Arbitrate   bool       `json:"-"`
	// Arbitrations are the arbitrations of the findings of the demand (decision 98; arbitration.go).
	Arbitrations []Arbitration `json:"arbitrations,omitempty"`
	// Contract is what the analysis asked and a person answered (decision 99; contract.go), and
	// ContractRule says the rule is on at this step (Step; not stored).
	Contract     *Contract `json:"contract,omitempty"`
	ContractRule bool      `json:"-"`
	// Premises are what development assumed after the analysis (decision 99).
	Premises []Premise `json:"premises,omitempty"`
	// Recovery is what the controller did by itself after a failure of the platform (decision 100;
	// recovery.go): the re-entries, the one it waits for and the stop when they ran out. nil before it
	// and with it off. AutoRetry says the rule is on at this step (Step; not stored).
	Recovery  *Recovery `json:"recovery,omitempty"`
	AutoRetry bool      `json:"-"`
	// Attachment is the optional support zip of the request (see attachment.go).
	Attachment *Attachment `json:"attachment,omitempty"`
	// AttachmentRemoved is set when a human removed the attachment after the backlog.
	AttachmentRemoved *AttachmentRemoval `json:"attachment_removed,omitempty"`
	// Kind is the kind of demand (Bug, Improvement or Test), required at creation. Demands created
	// before the field have it empty and keep the flow they had.
	Kind string `json:"kind"`
	// Test, in a demand of kind Test, is the branch a person developed the card on and the commit
	// of it the demand tests (testkind.go); nil in every other demand.
	Test *TestScope `json:"test,omitempty"`
	// VisualProposal asks the analysis of an improvement for a visual proposal (phase 3: only
	// recorded for now).
	VisualProposal bool `json:"visual_proposal,omitempty"`
	// Proposal is the latest proposal of the analysis of an improvement: waiting for a human
	// while Status is AwaitingApproval, part of the request once approved.
	Proposal *DemandProposal `json:"proposal,omitempty"`
	// ProposalReturns are the proposals sent back by humans, oldest first.
	ProposalReturns []ProposalReturn `json:"proposal_returns,omitempty"`
	// RuleBlock is the declaration that holds a bug for a human while Status is RuleBlocked:
	// the analysis or the review said the fix changes a business rule (or was not sure).
	RuleBlock *RuleDeclaration `json:"rule_block,omitempty"`
	// RuleFlag is the developer's flag on a bug: the fix needed to touch a business rule. It
	// never holds the demand; the review receives it with the real diff.
	RuleFlag *RuleDeclaration `json:"rule_flag,omitempty"`
	// RuleDecisions are the human decisions on business rule blocks, oldest first.
	RuleDecisions []RuleDecision `json:"rule_decisions,omitempty"`
	// Impasse marks a demand stopped because a tester or reviewer saw, in the history of the
	// demand, that its request repeats one already tried and refused or opposes another
	// stage. It waits for a human like the cycle limit, with Feedback as the pending findings.
	Impasse bool `json:"impasse,omitempty"`
	// HumanNotes are the guidance humans wrote when they decided on the demand (more cycles,
	// impasse, guide and resume, move to another column, go on without a linked demand),
	// oldest first. Every later stage receives them, and the PR/MR lists them.
	HumanNotes []HumanNote `json:"human_notes,omitempty"`
	// Sources are the sources of consultation frozen when the demand left the backlog, with
	// the commit of each one (source.go). Only a human action changes them (engine.RefreshSources).
	Sources []DemandSource `json:"sources,omitempty"`
	// Mentions are the sources the request names (@slug, mention.go): part of the request, so
	// edited only in the backlog. With IncludedSources they choose the "on demand" sources the
	// demand receives (engine.wantedSources).
	Mentions []SourceMention `json:"mentions,omitempty"`
	// IncludedSources are the "on demand" sources a human included after the backlog
	// (engine.IncludeSource); a later refresh keeps them.
	IncludedSources []SourceInclusion `json:"included_sources,omitempty"`
	// Link is the change in another product the analysis declared (link.go), with the human
	// decision on it; LinkedFrom, in a linked demand, is the demand that asked for it.
	Link       *DemandLink `json:"link,omitempty"`
	LinkedFrom *LinkOrigin `json:"linked_from,omitempty"`
	// External is the card of an external board the demand was imported from (card.go).
	External *ExternalCard `json:"external,omitempty"`
	// CardLink is the link of the PR of the demand to the card External (writeback.go), written
	// after the PR opens; nil: there is no card, or the provider has no such link.
	CardLink *CardLink `json:"card_link,omitempty"`
	// PR is what the provider says about the PR/MR of the demand since it opened (decision 111;
	// pullrequest.go); nil: never asked.
	PR *PullRequest `json:"pull_request,omitempty"`
	// CardMove is the move of the card External to the place of the moment the demand reached
	// (decision 112; cardflow.go), written after the demand gets there; nil: nothing was asked.
	CardMove *CardMove `json:"card_move,omitempty"`
	// CardRefinement is the refinement written to the card External when a human approves the
	// proposal (writeback.go, decision 38); nil: nothing to write.
	CardRefinement *CardRefinement `json:"card_refinement,omitempty"`
	// Triage is what the triage of the card said, when the demand was approved in it (triage.go):
	// context for the analysis and the impacted products of the refinement.
	Triage *TriageOrigin `json:"triage,omitempty"`
	// Ref is the number of the board card (imported) or the internal ID a human gave at
	// creation: unique among the demands of the product that are not cancelled, and the name
	// of the branch (route.go, BranchName). Empty in demands created before the field.
	Ref string `json:"ref,omitempty"`
	// Moves are the human decisions that moved the card to another column (route.go), oldest
	// first. A demand with one ends without a PR/MR.
	Moves []ManualMove `json:"moves,omitempty"`
	// Preexisting are the problems older than the demand that the latest approved analysis
	// declared, with the human decision on each one (preexisting.go).
	Preexisting *PreexistingBlock `json:"preexisting,omitempty"`
	// Unverifiable are the acceptance criteria a stage declared it cannot verify on the platform,
	// with the decision on each one (unverifiable.go); nil: none was declared.
	Unverifiable *UnverifiableBlock `json:"unverifiable,omitempty"`
	// HumanCheck marks a demand delivered (PR/MR opened or branch closed) with criteria accepted
	// without verification: "Finalizado, precisa de conferência e testes humanos".
	HumanCheck bool `json:"human_check,omitempty"`
	// CardCheck is the write of the human check to the card of the demand (writeback.go); nil:
	// nothing to write.
	CardCheck *CardCheck `json:"card_check,omitempty"`
	// GivenUp is the report of the latest give-up of the demand (giveup.go): kept after a person
	// reopened it (GivenUp.Reopened), for the history. The demand is given up while Status is GivenUp.
	GivenUp *GiveUpReport `json:"given_up,omitempty"`
	// CardNotes are the writes of the give-up and of its reopening to the card of the demand, the same
	// way as CardCheck (engine/writeback.go), oldest first.
	CardNotes []CardCheck `json:"card_notes,omitempty"`
	// Owner is the user responsible for the demand (question.go): who created it in the panel or
	// released it, when that is a user; editable with demands.operate. Empty: the owner of the
	// product answers for it.
	Owner string `json:"owner,omitempty"`
	// StageModel is the model of the harness a stage runs with, over the model of the account for
	// the role (set by the escalation route, ladder.go); empty: the account's.
	StageModel map[Stage]string `json:"stage_model,omitempty"`
	// RouteRung is the rung of the route of the product in force in each authoring stage, from 1;
	// absent: the stage is not on the route (no route, or a person chose its harness).
	RouteRung map[Stage]int `json:"route_rung,omitempty"`
	// RouteFresh are the stages whose route changed and that did not run since: the draw does not
	// prefer the account that worked on them before (engine.Choose).
	RouteFresh []Stage `json:"route_fresh,omitempty"`
	// Bench is the session of each role of the demand and what it keeps between entries (decisions 89
	// and 90; bench.go); nil in the demands that never ran a stage with it.
	Bench *Bench `json:"bench,omitempty"`
	// RoleWait: the demand waits for the account of the role of its stage (bench.go); nil otherwise.
	RoleWait *RoleAccountWait `json:"role_wait,omitempty"`
	// Convergence says that the rule of what returns the demand (decision 92) is on for the run being
	// prepared: the engine sets it from the settings at every step. Never stored nor served.
	Convergence bool `json:"-"`
	// CommitResults are the results of the official checks of the commits of the demand (decision 93;
	// commitchecks.go), the latest last; nil in the demands before it.
	CommitResults []CommitResult `json:"commit_results,omitempty"`
	// CommitChecks says that the checks once per commit (decision 93) are on for the run being
	// prepared: the engine sets it from the settings at every step. Never stored nor served.
	CommitChecks bool `json:"-"`
	// EvidenceBook says that the evidence book (decision 94) is on for the run being prepared, and Book
	// is the book as the engine refreshed it for the commit of the stage (book.go): set at every step,
	// never stored nor served with the demand (the book is its own record).
	EvidenceBook bool       `json:"-"`
	Book         *BookState `json:"-"`
	// TriageDossier is the dossier of the deep triage of the card (decision 114), read from its run for
	// the prompt of the analysis: never stored nor served with the demand.
	TriageDossier *Dossier `json:"-"`
	// Autonomy is the record of the decisions taken without a person after the analysis (decision 95;
	// autonomy.go): the problems older than the demand treated separately and the reservations of its
	// criteria; nil in the demands before it. FollowUp marks a demand the Praxis opened, on hold, for
	// such a problem, with the demands it came from; nil in every other demand.
	Autonomy *AutoDecisions `json:"autonomy,omitempty"`
	FollowUp *FollowUp      `json:"follow_up,omitempty"`
	// Baselines are the newest results of the checks on the commit of the target the demand observed
	// (decision 96, baseline.go); the product keeps them too, by key.
	Baselines []BaselineResult `json:"baselines,omitempty"`
	// Separate says that the rule of decision 95 is on for the run being prepared: the engine sets it
	// from the settings at every step. Never stored nor served.
	Separate bool `json:"-"`
	// BaseCompare says that the failed official checks are compared with the base (decision 96): the
	// rule on and the product able to run them. Set at every step; never stored nor served.
	BaseCompare bool `json:"-"`
	// OpenFollowUps is how many open follow-up cards of the product the stage receives in
	// input/acompanhamento.json (decision 95, 20/12/2026), set at each step; zero: no file, no text.
	OpenFollowUps int `json:"-"`
}

// HumanNote is a guidance text a human gave to the stages of a demand.
type HumanNote struct {
	AuthorID   string  `json:"author_id,omitempty"`
	RoomID     string  `json:"room_id,omitempty"`
	DecisionID string  `json:"decision_id,omitempty"`
	Stages     []Stage `json:"stages,omitempty"`
	ExpiresAt  string  `json:"expires_at,omitempty"`
	By         string  `json:"by"`
	At         string  `json:"at"`
	Text       string  `json:"text"`
}

// RuleBlocked is the status of a bug whose analysis or review said the fix changes a business
// rule. It stays in that stage until a human accepts, converts it into an improvement or
// cancels it. The scheduler never takes it.
const RuleBlocked = "rule_blocked"

// Answers of a business rule declaration.
const (
	RuleNo        = "no"
	RuleYes       = "yes"
	RuleUncertain = "uncertain"
)

// BusinessRule is what a stage of a bug declares about the business rule the fix touches.
type BusinessRule struct {
	Changes     string `json:"changes"`      // no, yes or uncertain
	CurrentRule string `json:"current_rule"` // the rule as it is today
	Source      string `json:"source"`       // where it comes from: document, test, other routines, the request
	Change      string `json:"change"`       // what changes in the rule, or why it does not change
}

// Complete reports whether the declaration has a valid answer and every text.
func (r *BusinessRule) Complete() bool {
	return r != nil && Contains([]string{RuleNo, RuleYes, RuleUncertain}, r.Changes) && strings.TrimSpace(r.CurrentRule) != "" && strings.TrimSpace(r.Source) != "" && strings.TrimSpace(r.Change) != ""
}

// Blocks reports whether the declaration says the rule changes or is not sure: lack of
// certainty is never a "no".
func (r *BusinessRule) Blocks() bool { return r != nil && r.Changes != RuleNo }

// RuleDeclaration is a declaration kept in the demand, with the stage, run and agent that made it.
type RuleDeclaration struct {
	BusinessRule
	Stage     Stage  `json:"stage"`
	RunID     string `json:"run_id"`
	AgentID   string `json:"agent_id"`
	CreatedAt string `json:"created_at"`
}

// Human decisions on a business rule block.
const (
	RuleAccepted  = "accepted"  // the bug goes on with the rule change
	RuleConverted = "converted" // the bug became an improvement
)

// RuleDecision is what a human decided on a business rule block.
type RuleDecision struct {
	Action string       `json:"action"` // accepted or converted
	Stage  Stage        `json:"stage"`  // where the demand was blocked
	Rule   BusinessRule `json:"rule"`   // the declaration decided on
	By     string       `json:"by"`
	At     string       `json:"at"`
	Text   string       `json:"text,omitempty"`
	// Keep tells, in a conversion after development, whether the changes already made stay
	// on the branch (Text says what stays) or the branch went back to its origin commit.
	Keep bool `json:"keep,omitempty"`
}

// Conversion returns the latest conversion of a bug into an improvement, or nil.
func (d Demand) Conversion() *RuleDecision {
	for i := len(d.RuleDecisions) - 1; i >= 0; i-- {
		if d.RuleDecisions[i].Action == RuleConverted {
			return &d.RuleDecisions[i]
		}
	}
	return nil
}

// AcceptedRules returns the rule changes humans accepted on this demand, oldest first.
func (d Demand) AcceptedRules() []RuleDecision {
	out := []RuleDecision{}
	for _, r := range d.RuleDecisions {
		if r.Action == RuleAccepted {
			out = append(out, r)
		}
	}
	return out
}

// CleanDecisionText trims and bounds the text of a human decision on a block; required says
// whether it may be empty.
func CleanDecisionText(text string, required bool) (string, error) {
	text = strings.TrimSpace(text)
	if (required && text == "") || utf8.RuneCountInString(text) > MaxReturnText {
		if required {
			return text, fmt.Errorf("explique a decisão (até %d caracteres)", MaxReturnText)
		}
		return text, fmt.Errorf("o texto aceita até %d caracteres", MaxReturnText)
	}
	return text, nil
}

// Kinds of demand.
const (
	Bug         = "bug"         // restores an anomalous behavior without changing a business rule
	Improvement = "improvement" // changes the product: a human approves the proposal before development
)

// AwaitingApproval is the status of an improvement whose analysis produced a proposal that a
// human has to approve or send back. The scheduler never takes it.
const AwaitingApproval = "awaiting_approval"

// Proposal is what the analysis of an improvement proposes, in business language.
type Proposal struct {
	Understanding      string   `json:"understanding"`
	Proposed           string   `json:"proposal"`
	Impacts            []string `json:"impacts"`
	AffectedRoutines   []string `json:"affected_routines"`
	AcceptanceCriteria []string `json:"acceptance_criteria"`
	// UserStory and Requirements refine the request for the product team (decision 38): required
	// in an approved analysis of an improvement from then on, absent in the proposals made before.
	UserStory    *UserStory `json:"user_story,omitempty"`
	Requirements []string   `json:"requirements,omitempty"`
}

// UserStory is the user story of an improvement, in its three parts: "Como <Who>, quero <What>,
// para <Why>".
type UserStory struct {
	Who  string `json:"who"`
	What string `json:"what"`
	Why  string `json:"why"`
}

// Complete reports whether the three parts were filled in.
func (s *UserStory) Complete() bool {
	return s != nil && strings.TrimSpace(s.Who) != "" && strings.TrimSpace(s.What) != "" && strings.TrimSpace(s.Why) != ""
}

// Text is the story as one sentence. A part that repeats its own lead word ("Como", "quero",
// "para") or ends with punctuation is cleaned, so the sentence never reads "Como como".
func (s *UserStory) Text() string {
	if !s.Complete() {
		return ""
	}
	part := func(text, lead string) string {
		text = strings.TrimSpace(text)
		if len(text) > len(lead) && strings.EqualFold(text[:len(lead)], lead) && text[len(lead)] == ' ' {
			text = strings.TrimSpace(text[len(lead):])
		}
		return strings.TrimSpace(strings.TrimRight(text, ".,;: "))
	}
	return fmt.Sprintf("Como %s, quero %s, para %s.", part(s.Who, "como"), part(s.What, "quero"), part(s.Why, "para"))
}

// Refined reports whether the proposal has the user story and the requirements.
func (p *Proposal) Refined() bool {
	if p == nil || !p.UserStory.Complete() || len(p.Requirements) == 0 {
		return false
	}
	for _, r := range p.Requirements {
		if strings.TrimSpace(r) == "" {
			return false
		}
	}
	return true
}

// Complete reports whether every part of the proposal was filled in.
func (p *Proposal) Complete() bool {
	if p == nil || strings.TrimSpace(p.Understanding) == "" || strings.TrimSpace(p.Proposed) == "" {
		return false
	}
	for _, list := range [][]string{p.Impacts, p.AffectedRoutines, p.AcceptanceCriteria} {
		if len(list) == 0 {
			return false
		}
		for _, item := range list {
			if strings.TrimSpace(item) == "" {
				return false
			}
		}
	}
	return true
}

// DemandProposal is a proposal kept in the demand, with the run and analyst that produced it
// and, once approved, who approved it.
type DemandProposal struct {
	Proposal
	RunID      string `json:"run_id"`
	AgentID    string `json:"agent_id"`
	CreatedAt  string `json:"created_at"`
	ApprovedBy string `json:"approved_by,omitempty"`
	ApprovedAt string `json:"approved_at,omitempty"`
	// Screens are the validated screens of a visual proposal (visual.go), in the output of RunID.
	Screens []Screen `json:"screens,omitempty"`
}

// Approved reports whether a human approved the proposal of the demand.
func (d Demand) Approved() bool { return d.Proposal != nil && d.Proposal.ApprovedAt != "" }

// ProposalReturn is a proposal sent back by a human, with what was missing and, optionally,
// images (kept in ReturnImagesDir/ID) and the request for a visual proposal from then on.
type ProposalReturn struct {
	By     string        `json:"by"`
	At     string        `json:"at"`
	Text   string        `json:"text"`
	ID     string        `json:"id,omitempty"`
	Images []ReturnImage `json:"images,omitempty"`
	Visual bool          `json:"visual,omitempty"`
}

// MaxReturnText bounds the text of a returned proposal, in characters.
const MaxReturnText = 10000

// CleanReturn trims and checks the text a human writes when sending a proposal back.
func CleanReturn(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > MaxReturnText {
		return text, fmt.Errorf("explique o que faltou na proposta (até %d caracteres)", MaxReturnText)
	}
	return text, nil
}

// ValidateKind checks the kind of a new or edited request and the visual proposal option.
func ValidateKind(kind string, visual bool) error {
	if kind != Bug && kind != Improvement {
		return errors.New("informe o tipo da demanda: bug (correção) ou improvement (melhoria)")
	}
	if visual && kind != Improvement {
		return errors.New("proposta visual só pode ser pedida numa melhoria")
	}
	return nil
}

type Evidence struct {
	Criterion string `json:"criterion"`
	Action    string `json:"action"`
	Result    string `json:"result"`
	Artifact  string `json:"artifact"`
	// The proof of a criterion for the evidence book (decision 94; book.go): the criterion by its ID,
	// what proves it (test, run, proof, gate; empty for a reading, which proves nothing) and its
	// reference (the command of tests or a file of the output, the ID of a proof of the book, the name
	// of an official check), with the test file of a test.
	CriterionID string `json:"criterion_id,omitempty"`
	Basis       string `json:"basis,omitempty"`
	Ref         string `json:"ref,omitempty"`
	TestFile    string `json:"test_file,omitempty"`
}
type TestEvidence struct {
	DecisionIDs []string `json:"decision_ids,omitempty"`
	Name        string   `json:"name"`
	Command     string   `json:"command"`
	Status      string   `json:"status"`
}
type Report struct {
	Prerequisites  *PrerequisiteReport `json:"prerequisites,omitempty"`
	Verdict        string              `json:"verdict"`
	Summary        string              `json:"summary"`
	Plan           []string            `json:"plan"`
	Assumptions    []string            `json:"assumptions"`
	Findings       []string            `json:"findings"`
	FindingDetails []Finding           `json:"finding_details,omitempty"`
	Evidence       []Evidence          `json:"evidence"`
	Tests          []TestEvidence      `json:"tests"`
	// Proposal is required in the approved analysis of an improvement; null elsewhere.
	Proposal *Proposal `json:"proposal,omitempty"`
	// BusinessRule is required in the approved analysis and review of a bug and optional in its
	// development (the developer's flag); null elsewhere.
	BusinessRule *BusinessRule `json:"business_rule,omitempty"`
	// Impasse, in a changes_requested of the tester or the reviewer, says that the request
	// repeats one already tried and refused or opposes another stage: a human decides.
	Impasse string `json:"impasse,omitempty"`
	// LinkedDemand, only in an approved analysis, declares that the request needs a change in
	// another product, one of the sources of this one (link.go); null elsewhere.
	LinkedDemand *LinkRequest `json:"linked_demand,omitempty"`
	// Preexisting, only in an approved analysis, are the problems older than the demand that make
	// a mandatory check fail or get in the way of the request (preexisting.go); empty elsewhere.
	Preexisting []Preexisting `json:"preexisting,omitempty"`
	// Unverifiable, only in development, testing and review, are the acceptance criteria the
	// platform cannot verify (unverifiable.go); empty elsewhere and when there is none.
	Unverifiable []Unverifiable `json:"unverifiable,omitempty"`
	// OutOfReach, only in a blocked analysis of a product that turned the refusal on (decision 117;
	// refusal.go), says the platform cannot develop and test the request, and why; null elsewhere.
	OutOfReach *OutOfReach `json:"out_of_reach,omitempty"`
	// Triage, only in the run of a triage of a card (triage.go), is its answer; null elsewhere.
	Triage *TriageReport `json:"triage,omitempty"`
	// Coordination, only in the run of a coordination (coordination.go), is its answer; null
	// elsewhere.
	Coordination *CoordinationAnswer `json:"coordination,omitempty"`
	// CodeAnswer, only in the run that answers a question about the code the model of the coordinator
	// asked (coordination.go, CodeAnalysis), is its answer; null elsewhere.
	CodeAnswer *CodeAnswer `json:"code_answer,omitempty"`
	// Arbitration, only in the run of the arbiter of a finding (decision 98; arbitration.go), is its
	// answer; null elsewhere.
	Arbitration *ArbitrationAnswer `json:"arbitration,omitempty"`
	// Questions, only in the analysis under the contract (decision 99; contract.go), are the questions
	// for a person; Premises, only in development, what it assumed after the analysis.
	Questions []ReportQuestion `json:"questions,omitempty"`
	Premises  []ReportPremise  `json:"premises,omitempty"`
	// Chat, only in the run of a turn of the chat (chat.go), is its answer; null elsewhere.
	Chat *ChatAnswer `json:"chat,omitempty"`
}
type CheckResult struct {
	EffectivePassed      *bool                 `json:"effective_passed,omitempty"`
	DecisionApplications []DecisionApplication `json:"decision_applications,omitempty"`
	Attempt              int                   `json:"attempt,omitempty"`
	Name                 string                `json:"name"`
	Kind                 string                `json:"kind"`
	Command              string                `json:"command"`
	Passed               bool                  `json:"passed"`
	// Skipped marks a gate that did not run because the demand changed no file of its paths.
	Skipped bool `json:"skipped,omitempty"`
	// Waived marks a gate that failed but that a human waived in the demand by ignoring a
	// preexisting problem (preexisting.go): the failure is recorded and does not hold it.
	Waived bool `json:"waived,omitempty"`
	// TimedOut marks a gate that ended by its own time limit, with the stage still running.
	TimedOut   bool   `json:"timed_out,omitempty"`
	Output     string `json:"output"`
	DurationMS int64  `json:"duration_ms"`
	// nil is a legacy observation without a reliable completion measurement.
	DurationComplete *bool `json:"duration_complete,omitempty"`
	// Artifacts are the evidence files the gate left in EvidenceDir, relative to the run's
	// artifact folder (gates/NN-name/...).
	Artifacts   []string                `json:"artifacts,omitempty"`
	Failure     *CheckFailure           `json:"failure,omitempty"`
	Reused      *ReusedCheck            `json:"reused,omitempty"`
	CaseResults *CaseResults            `json:"case_results,omitempty"`
	Environment *ObservationEnvironment `json:"environment,omitempty"`
	// Baseline is the comparison of a failed check with the same check on the commit of the target,
	// without the demand (decision 96, baseline.go), and BaselineApplications the failures the base
	// covers: of the controller and of this round only. Nil and empty before it, with it off and for a
	// check that did not fail.
	Baseline             *CheckBaseline        `json:"baseline,omitempty"`
	BaselineApplications []BaselineApplication `json:"baseline_applications,omitempty"`
}

// EvidenceDir is where a gate leaves evidence files, relative to its workspace. The gate
// receives the absolute path in PRAXIS_EVIDENCE; the controller moves the folder to the run's
// artifacts after each gate, so it never counts as a change to the product.
const EvidenceDir = ".praxis-evidencias"

// GateLimitWords is how the error of a gate that outlived its own time limit begins
// (runner.GateLimit); the output of such a gate ends with it.
const GateLimitWords = "limite de tempo da verificação esgotado"

// HitLimit reports a gate that ended by its own time limit. A result recorded before TimedOut
// existed is read by the words its output carries.
func (c CheckResult) HitLimit() bool {
	return c.TimedOut || strings.Contains(c.Output, GateLimitWords)
}

type Run struct {
	InputBinding   *InputBinding       `json:"input_binding,omitempty"`
	VerifiedInputs []FileInputIdentity `json:"verified_inputs,omitempty"`
	ID             string              `json:"id"`
	DemandID       string              `json:"demand_id"`
	Stage          Stage               `json:"stage"`
	AgentID        string              `json:"agent_id"`
	Harness        string              `json:"harness"`
	Model          string              `json:"model,omitempty"` // the model that answered a coordination in the controller (Harness ModelHarness), or the model of a stage set by the escalation route (Demand.StageModel); empty otherwise: the account's
	Iteration      int                 `json:"iteration"`
	Status         string              `json:"status"`
	InputSHA       string              `json:"input_sha"`
	OutputSHA      string              `json:"output_sha,omitempty"`
	Report         *Report             `json:"report,omitempty"`
	Checks         []CheckResult       `json:"checks"`
	GateReuse      *GateReuseResult    `json:"gate_reuse,omitempty"`
	Error          string              `json:"error,omitempty"`
	StartedAt      string              `json:"started_at"`
	FinishedAt     string              `json:"finished_at,omitempty"`
	Times          PhaseTimes          `json:"times,omitempty"`

	CheckpointResult *CheckpointResult `json:"checkpoint_result,omitempty"`

	// Guidance is the commit the repository guidance (ConfigDir) of this run came from.
	Guidance *Guidance `json:"guidance,omitempty"`
	// Screens are the validated screens of the visual proposal of this analysis (visual.go): each
	// analysis that delivered a proposal is one version of it.
	Screens []Screen `json:"screens,omitempty"`
	// Repairs are the reopenings of the session of this stage for the agent to correct a report
	// the controller could not accept (decision 84), in order.
	Repairs []ReportRepair `json:"repairs,omitempty"`
	// Partial says that the agent of this stage ran out of time and its session was reopened
	// for a partial report (decision 85).
	Partial *PartialDelivery `json:"partial,omitempty"`
	// Lost is why this stage ended without a result on the work (LostClasses), recorded from the
	// kind of its error when it ended (decision 88); empty in a run with a result and in the runs
	// recorded before the field, which the flow metrics classify by their text.
	Lost string `json:"lost,omitempty"`
	// Session says how this run used the session of its role (decision 89; bench.go); nil in the runs
	// before the field and in the ones without a role.
	Session *RunSession `json:"session,omitempty"`
	// Convergence is what the rule of what returns the demand (decision 92) did with the findings of
	// this entry of testing or review; nil in the runs before it and with the rule off.
	Convergence *RunConvergence `json:"convergence,omitempty"`
	// CommitChecks are the rounds of the official checks of this run under decision 93; nil in the runs
	// before it, with it off and in the runs without a round.
	CommitChecks *RunCommitChecks `json:"commit_checks,omitempty"`
	// ChecksOnly: a testing run that ran only the official checks, at its start, and returned the demand
	// to development on a failure without starting the agent (decision 93).
	ChecksOnly bool `json:"checks_only,omitempty"`
	// Book is what the entry did with the evidence book (decision 94): proofs created, cited and
	// fallen, criteria covered without a proof; nil before it, with it off and in the stages it does
	// not judge.
	Book *RunBook `json:"book,omitempty"`
	// Autonomy is what the rule of decision 95 did with the entry (autonomy.go); nil in the runs before
	// it or with it off.
	Autonomy *RunAutonomy `json:"autonomy,omitempty"`
	// Baseline is what the comparison of the failed checks with the base did in the run (decision 96);
	// nil when no check failed, before it and with it off.
	Baseline *RunBaseline `json:"baseline,omitempty"`
	// Environment is what the stage did with the environment of its demand (decision 101); nil when the
	// demand has none, and in the runs before it.
	Environment *RunEnvironment `json:"environment,omitempty"`
	// TriageMode is TriageDeep in the run of a deep triage (decision 114); empty in any other.
	TriageMode string `json:"triage_mode,omitempty"`
	// Usage is what the harness informed of each opening of the agent of a deep triage: the
	// execution, the corrections and the partial delivery; nil when it informed nothing.
	Usage []RunUsage `json:"usage,omitempty"`
	// WebEnv are the names of the variables of the test environment whose value the agent of a deep
	// triage put in a search or in an address: the triage was refused for it.
	WebEnv []string `json:"web_env,omitempty"`
}

// EnvironmentWait is a demand whose stage waits for the test environment of its product.
// Attempts counts the checks that failed in a row since Since; the next one is not before
// Until; Reason is what the last one said, masked.
type EnvironmentWait struct {
	Attempts int    `json:"attempts"`
	Since    string `json:"since"`
	Until    string `json:"until"`
	Reason   string `json:"reason"`
}

// PartialDelivery is the reopening of a stage whose agent ran out of time. Result is
// "delivered" (the agent delivered a report, which the stage went on with), "kept" (it
// delivered a stop with nothing to decide: the report is on record and the stage still ends
// by its time limit) or "failed" (the session could not be reopened or delivered nothing).
type PartialDelivery struct {
	At     string `json:"at"`
	Result string `json:"result,omitempty"`
}

// ReportRepair is one reopening of the session of a stage. Refusal is what the controller could
// not accept; Result, what came of it: "corrected" (the report delivered again was accepted),
// "refused" (it was refused again), "failed" (the reopening itself did not deliver) or
// "interrupted" (the run ended before the answer was looked at).
type ReportRepair struct {
	At      string `json:"at"`
	Refusal string `json:"refusal"`
	Result  string `json:"result,omitempty"`
}
type Event struct {
	ID        int64  `json:"id"`
	DemandID  string `json:"demand_id"`
	Kind      string `json:"kind"`
	Message   string `json:"message"`
	CreatedAt string `json:"created_at"`
	// Actor and Via say who ran an action of the catalog and by which way (ActionVia), apart from
	// the message, which already names the person: the timeline can say "Ana, pelo chat" without
	// reading the text. Empty in the other events and in the ones written before them.
	Actor string `json:"actor,omitempty"`
	Via   string `json:"via,omitempty"`
}

func Contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
func Add(xs []string, s string) []string {
	if !Contains(xs, s) {
		return append(xs, s)
	}
	return xs
}
func Routing(m map[Stage]string) error {
	for s, h := range m {
		if !IsStage(s) || (h != "" && h != "random" && h != "claude" && h != "codex") {
			return errors.New("etapa ou harness inválido")
		}
	}
	return nil
}
func ValidateProduct(p *Product) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || p.RepoURL == "" || p.BaseBranch == "" || p.TargetBranch == "" {
		return errors.New("nome, repositório e branches são obrigatórios")
	}
	if p.Provider != "github" && p.Provider != "gitlab" && p.Provider != "azure" {
		return errors.New("provedor deve ser github, gitlab ou azure")
	}
	if p.Repository == "" {
		return errors.New("identificador do repositório no provedor é obrigatório")
	}
	if p.RunnerImage == "" {
		p.RunnerImage = "praxis-runner:local"
	}
	if p.Platform == "" {
		p.Platform = "linux"
	}
	if p.Platform != "linux" && p.Platform != "windows" {
		return errors.New("plataforma deve ser linux ou windows")
	}
	if p.Platform == "linux" {
		p.VMImage = ""
		if strings.TrimSpace(p.SetupCommand) != "" {
			return errors.New("o comando de preparo da VM só existe em produto Windows")
		}
	} else if !vmImageName.MatchString(p.VMImage) {
		return errors.New("produto Windows requer o nome da imagem de VM (minúsculas, números, '.', '-' ou '_')")
	}
	if p.SetupCommand = strings.TrimSpace(p.SetupCommand); len(p.SetupCommand) > MaxSetupCommand {
		return fmt.Errorf("o comando de preparo da VM aceita até %d caracteres", MaxSetupCommand)
	}
	if p.EnvironmentCheck = strings.TrimSpace(p.EnvironmentCheck); len(p.EnvironmentCheck) > MaxSetupCommand {
		return fmt.Errorf("o comando de conferência do ambiente aceita até %d caracteres", MaxSetupCommand)
	}
	if p.EnvironmentCheck == "" {
		p.EnvironmentCheckSeconds = 0
	} else if p.EnvironmentCheckSeconds == 0 {
		p.EnvironmentCheckSeconds = DefaultEnvironmentCheckSeconds
	}
	if p.EnvironmentCheck != "" && (p.EnvironmentCheckSeconds < 5 || p.EnvironmentCheckSeconds > MaxEnvironmentCheckSeconds) {
		return fmt.Errorf("o tempo da conferência do ambiente deve estar entre 5 e %d segundos", MaxEnvironmentCheckSeconds)
	}
	if p.MaxConcurrent == 0 {
		p.MaxConcurrent = 2
	}
	if p.MaxConcurrent < 1 || p.MaxConcurrent > 16 {
		return errors.New("concorrência deve estar entre 1 e 16")
	}
	if p.MaxIterations == 0 {
		p.MaxIterations = 3
	}
	if p.MaxIterations < 1 || p.MaxIterations > 10 {
		return errors.New("limite de ciclos deve estar entre 1 e 10")
	}
	if err := p.validCost(); err != nil {
		return err
	}
	if p.StageTimeoutMinutes == 0 {
		p.StageTimeoutMinutes = 45
	}
	if p.StageTimeoutMinutes < 1 || p.StageTimeoutMinutes > 240 {
		return errors.New("timeout deve estar entre 1 e 240 minutos")
	}
	if p.Slug = strings.TrimSpace(p.Slug); p.Slug != "" {
		if err := ValidateSlug(p.Slug); err != nil {
			return err
		}
	}
	if err := validateSources(p); err != nil {
		return err
	}
	if err := validateAutoImport(p); err != nil {
		return err
	}
	if err := validateTriage(p); err != nil {
		return err
	}
	if err := validateResources(p); err != nil {
		return err
	}
	if err := validDemandEnv(p); err != nil {
		return err
	}
	if p.Owner, p.OwnerBackup = strings.TrimSpace(p.Owner), strings.TrimSpace(p.OwnerBackup); p.Owner == "" && p.OwnerBackup != "" {
		return errors.New("quem responde: escolha o responsável antes do substituto")
	}
	if p.Owner != "" && p.Owner == p.OwnerBackup {
		return errors.New("quem responde: o substituto é outra pessoa, não o responsável")
	}
	if err := ValidateLadder(p.Ladder); err != nil {
		return err
	}
	if err := validateEscalation(p); err != nil {
		return err
	}
	if err := ValidateWaitDeadline(p.WaitDeadlineDays); err != nil {
		return err
	}
	// A reference-only product receives no demand: nothing of it is ever checked.
	if len(p.Checks) == 0 && !p.ReferenceOnly {
		return errors.New("cadastre pelo menos um comando de verificação obrigatório")
	}
	if err := ValidateGateReuse(p.GateReuse); err != nil {
		return err
	}
	if err := ValidateHealth(p.Health); err != nil {
		return err
	}
	if err := ValidateDatabaseProfiles(p.DatabaseProfiles); err != nil {
		return err
	}
	names := map[string]bool{}
	for i, c := range p.Checks {
		if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Command) == "" || names[c.Name] {
			return errors.New("verificações precisam de nome único e comando")
		}
		if !Contains([]string{"unit", "api", "browser", "build", "integration"}, c.Kind) {
			return errors.New("tipo de verificação inválido")
		}
		names[c.Name] = true
		paths := []string{}
		for _, pattern := range c.Paths {
			if pattern = strings.TrimSpace(pattern); pattern != "" {
				paths = append(paths, pattern)
			}
		}
		if p.Checks[i].Paths = paths; len(paths) == 0 {
			p.Checks[i].Paths = nil
		}
		if c.TimeoutSeconds == 0 {
			p.Checks[i].TimeoutSeconds = 600
		} else if c.TimeoutSeconds < 1 || c.TimeoutSeconds > MaxCheckTimeout {
			return errors.New("timeout da verificação inválido")
		}
	}
	if len(p.TestPatterns) == 0 {
		p.TestPatterns = []string{"tests/**", "test/**", "**/*_test.go", "**/*.test.*", "**/*.spec.*"}
	}
	for _, pattern := range p.TestPatterns {
		if !ValidPattern(pattern) {
			return errors.New("padrão de teste inválido")
		}
	}
	// Clients iterate this map: never hand them null.
	if p.StageHarness == nil {
		p.StageHarness = map[Stage]string{}
	}
	states := []string{}
	for _, k := range NoticeKinds {
		if Contains(p.NotifyStates, k) {
			states = append(states, k)
		}
	}
	for _, k := range p.NotifyStates {
		if !Contains(NoticeKinds, k) {
			return errors.New("estado de aviso inválido: " + k)
		}
	}
	p.NotifyStates = nil
	if len(states) > 0 && len(states) < len(NoticeKinds) {
		p.NotifyStates = states
	}
	return Routing(p.StageHarness)
}

// modelName is a model as a harness takes it in its command line: one word.
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@\[\]-]{0,99}$`)

// hasRole reports whether the account takes the role.
func (a Agent) hasRole(role Stage) bool {
	for _, r := range a.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// DefaultModels is the model of each harness for an account without one of its own. The platform
// names it, instead of leaving it to the harness, so that an update of the harness does not change
// it, and picks models of a similar level, because the draw treats the harnesses as equals. The
// versions of deploy/runner.Dockerfile must know these names.
var DefaultModels = map[string]string{"claude": "claude-opus-5-5", "codex": "gpt-6.2-sol"}

// DefaultEffort is the reasoning effort of every run of a harness, whatever its model: the defaults
// of the harnesses are lower (medium in Claude Code, low in Codex). Both accept this name.
const DefaultEffort = "high"

// ModelFor is the model the account uses in a role: the one of the role or, without it, the one of
// the account or, without it, the default of the platform for its harness.
func (a Agent) ModelFor(role Stage) string {
	if m := a.RoleModels[role]; m != "" {
		return m
	}
	if a.Model != "" {
		return a.Model
	}
	return DefaultModels[a.Harness]
}

// ForRole is the account as a run of the role sees it: Model is the model of that role.
func (a Agent) ForRole(role Stage) Agent {
	a.Model = a.ModelFor(role)
	return a
}

// CleanRoleModels trims the models by role and drops the empty ones and the ones of a role the
// account does not have, as the form sends them.
func CleanRoleModels(a Agent) map[Stage]string {
	out := map[Stage]string{}
	for role, model := range a.RoleModels {
		if model = strings.TrimSpace(model); model != "" && a.hasRole(role) {
			out[role] = model
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func ValidateAgent(a Agent) error {
	if strings.TrimSpace(a.Name) == "" || !Contains([]string{"claude", "codex"}, a.Harness) {
		return errors.New("nome e harness válidos são obrigatórios")
	}
	if len(a.Roles) == 0 {
		return errors.New("selecione ao menos uma função")
	}
	for _, r := range a.Roles {
		if !IsRole(r) {
			return errors.New("função inválida")
		}
	}
	for role, model := range a.RoleModels {
		if !IsRole(role) || !a.hasRole(role) {
			return errors.New("modelo por função: a função não está marcada nesta conta")
		}
		if !modelName.MatchString(model) {
			return errors.New("modelo por função: use o nome do modelo como o harness o aceita, sem espaços (até 100 caracteres)")
		}
	}
	if a.Harness == "claude" && !Contains([]string{"claude_oauth", "api_key"}, a.AuthMode) {
		return errors.New("Claude requer token OAuth ou chave API")
	}
	if a.Harness == "codex" && !Contains([]string{"codex_auth_json", "api_key"}, a.AuthMode) {
		return errors.New("Codex requer auth.json ou chave API")
	}
	return nil
}

// ValidateReport checks the report of a stage of a demand of the given kind.
func ValidateReport(kind string, s Stage, r Report) error {
	if IsStage(s) {
		if err := ValidatePrerequisites(r.Prerequisites); err != nil {
			return err
		}
	}
	if err := ValidateFindings(r.FindingDetails); err != nil {
		return err
	}
	if !Contains([]string{"passed", "changes_requested", "blocked"}, r.Verdict) || strings.TrimSpace(r.Summary) == "" {
		return errors.New("parecer ausente ou inválido")
	}
	if s == Coordination {
		// A coordination answers (passed) or says why it cannot (blocked); the controller checks
		// the answer against the stop (ValidateCoordination).
		if r.Verdict == "changes_requested" {
			return errors.New("coordenação não pede correções: responda (passed) ou explique o impedimento (blocked)")
		}
		if r.Verdict == "passed" && r.Coordination == nil {
			return errors.New("coordenação aprovada sem resposta")
		}
		return nil
	}
	if s == Chat {
		// A turn of the chat answers (passed) or says why it cannot (blocked); the controller
		// checks the answer against the context of the turn (ValidateChat).
		if r.Verdict == "changes_requested" {
			return errors.New("a conversa não pede correções: responda (passed) ou explique o impedimento (blocked)")
		}
		if r.Verdict == "passed" && r.Chat == nil {
			return errors.New("conversa aprovada sem resposta")
		}
		return nil
	}
	if s == Triage {
		// A triage answers the card (passed) or says why it cannot be triaged (blocked).
		if r.Verdict == "changes_requested" {
			return errors.New("triagem não pede correções: entregue as notas (passed) ou explique o impedimento (blocked)")
		}
		if r.Verdict == "passed" {
			return validateTriageReport(r.Triage)
		}
		return nil
	}
	// The criteria the platform cannot verify (unverifiable.go): the closed list and the limits, in
	// any verdict. Whether a passed report may list them depends on the decisions of the demand
	// (NotAccepted), which the engine checks.
	// The other stages never declare them: the executor drops the field (runner/stage.go).
	if DeclaresUnverifiable(s) {
		if err := ValidateUnverifiable(r.Unverifiable); err != nil {
			return errors.New("parecer inválido: " + err.Error())
		}
	}
	// The refusal of a request out of reach (refusal.go): only the analysis declares it, and only
	// instead of going on. The executor drops the field where nobody asked for it (runner/stage.go).
	if r.OutOfReach != nil {
		if s != Analysis || r.Verdict != "blocked" {
			return errors.New("parecer inválido: out_of_reach só acompanha verdict=blocked na análise; se o pedido segue, out_of_reach é null")
		}
		if err := ValidateOutOfReach(r.OutOfReach); err != nil {
			return errors.New("parecer inválido: " + err.Error())
		}
	}
	if r.Verdict == "passed" {
		if s == Analysis && len(r.Plan) == 0 {
			return errors.New("análise sem plano")
		}
		if s == Analysis && kind == Improvement && !r.Proposal.Complete() {
			return errors.New("análise de melhoria sem proposta completa (entendimento, proposta, impactos, rotinas afetadas e critérios de aceite)")
		}
		if s == Analysis && kind == Improvement && !r.Proposal.Refined() {
			return errors.New("análise de melhoria sem o refinamento da proposta (história do usuário com quem, o quê e para quê, e ao menos um requisito)")
		}
		if (s == Analysis || s == Review) && kind == Bug && !r.BusinessRule.Complete() {
			return errors.New("parecer de correção sem a declaração de regra de negócio completa (changes no, yes ou uncertain, regra atual, origem e o que muda)")
		}
		if s == Analysis {
			if err := ValidateLinkRequest(r.LinkedDemand); err != nil {
				return err
			}
		}
		if (s == Testing || s == Review) && len(r.Evidence) == 0 {
			return errors.New("aprovação sem evidências")
		}
		if s == Testing && len(r.Tests) == 0 {
			return errors.New("teste sem comandos executados")
		}
		for _, e := range r.Evidence {
			if e.Criterion == "" || e.Action == "" || e.Result == "" {
				return errors.New("evidência incompleta")
			}
		}
		for _, t := range r.Tests {
			// The analysis only plans: it may list checks that were not run yet.
			if s != Analysis && (t.Command == "" || t.Status != "passed") {
				declared := ""
				if len(r.Preexisting) > 0 {
					declared = "; o teste que só falha pelo problema que você declarou em preexisting também fica fora de tests, com a saída num arquivo da pasta de saída citado em base_evidence ou evidence"
				}
				return fmt.Errorf("aprovação recusada: o teste %s está %s no parecer; uma aprovação só lista testes que passaram (falha de problema preexistente dispensado fica fora de tests; uma rodada na base, sem as alterações da demanda, que falha como esperado também fica fora de tests: grave a saída num arquivo da pasta de saída e cite o arquivo em evidence%s)", testLabel(t), testStatusLabel(t), declared)
			}
		}
	}
	return nil
}

// testLabel names a test of a report in an error: its name, or the start of its command.
func testLabel(t TestEvidence) string {
	label := strings.TrimSpace(t.Name)
	if label == "" {
		label = strings.TrimSpace(t.Command)
	}
	if label == "" {
		return "sem nome nem comando"
	}
	if r := []rune(label); len(r) > 120 {
		label = string(r[:120]) + "…"
	}
	return fmt.Sprintf("%q", label)
}

// testStatusLabel says why a test keeps a report from being an approval.
func testStatusLabel(t TestEvidence) string {
	if strings.TrimSpace(t.Command) == "" {
		return "sem comando"
	}
	switch t.Status {
	case "failed":
		return "como failed"
	case "not_run":
		return "como not_run"
	case "":
		return "sem status"
	}
	return fmt.Sprintf("com status %q", t.Status)
}
func TestPath(patterns []string, file string) bool {
	file = strings.ReplaceAll(file, "\\", "/")
	if strings.HasPrefix(file, "/") || strings.Contains(file, "..") {
		return false
	}
	for _, p := range patterns {
		if strings.HasSuffix(p, "/**") && strings.HasPrefix(file, strings.TrimSuffix(p, "**")) {
			return true
		}
		if strings.HasPrefix(p, "**/") {
			if ok, _ := path.Match(strings.TrimPrefix(p, "**/"), path.Base(file)); ok {
				return true
			}
		}
		if ok, _ := path.Match(p, file); ok {
			return true
		}
	}
	return false
}
func JSON(v any) string { b, _ := json.Marshal(v); return string(b) }
