package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/attachment"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// stage writes the inputs and the credential of one run. The caller removes auth.
func stage(root string, r Request) (in, out, auth string, err error) {
	in = filepath.Join(root, "input")
	out = filepath.Join(root, "output")
	auth = filepath.Join(root, "auth")
	for _, p := range []string{in, out, auth} {
		if err = os.MkdirAll(p, 0700); err != nil {
			return
		}
	}
	request := map[string]string{"harness": r.Agent.Harness, "model": r.Agent.Model, "effort": core.DefaultEffort, "auth_mode": r.Agent.AuthMode, "stage": string(r.Run.Stage)}
	if r.continues() {
		// The adapter resumes the conversation of the role (decision 89).
		request["session_mode"] = SessionContinue
	}
	if r.resume {
		// The adapter reopens the session of the stage instead of starting one (repair.go).
		request["resume"] = "1"
	} else if r.EnvironmentCheck != "" && core.IsStage(r.Run.Stage) && !r.Probe && !r.CodeQuestion {
		// The adapter checks the environment of the product before it starts the harness
		// (environment.go). A reopening does not: its stage already ran in this environment.
		seconds := r.EnvironmentCheckSeconds
		if seconds <= 0 {
			seconds = core.DefaultEnvironmentCheckSeconds
		}
		request["environment_check"], request["environment_check_seconds"] = r.EnvironmentCheck, strconv.Itoa(seconds)
	}
	if r.WebSearch && core.IsStage(r.Run.Stage) && !r.Probe && !r.CodeQuestion {
		// The web tools of the harness, by the privacy section of the product (decision 109); a
		// reopening keeps them, as its conversation had them. Without the option the request is the
		// one of before.
		request["web_search"] = "1"
	}
	if r.WebSearch && r.DeepTriage {
		// The deep triage has the internet by its own section of the registration (decision 114); the
		// adapter watches the values of the test environment in what goes out through the web tools.
		request["web_search"] = "1"
		if names := r.testEnv.Names(); len(names) > 0 {
			request["watch_env"] = strings.Join(names, ",")
		}
	}
	files := map[string][]byte{
		filepath.Join(in, "prompt.txt"):   []byte(r.Prompt),
		filepath.Join(in, "schema.json"):  []byte(r.schema()),
		filepath.Join(in, "mcp.json"):     []byte(`{"mcpServers":{}}`),
		filepath.Join(in, "request.json"): []byte(core.JSON(request)),
	}
	// A stage that does not receive the diff gets no file: an empty change.patch read as "the
	// diff is missing" and became a file prerequisite nobody could send. Whoever receives it
	// (and every run that is not a stage) keeps the file, also when the change is empty.
	if (!core.IsStage(r.Run.Stage) && !r.DeepTriage) || DiffDelivered(r.Demand, r.Run.Stage) {
		files[filepath.Join(in, "change.patch")] = r.Patch
	}
	// The whole prompt a resumption falls back to, and the diff since the commit the role saw last
	// (decision 89). A reopening keeps the files of its stage.
	if r.continues() && r.PromptFull != "" {
		files[filepath.Join(in, "prompt-full.txt")] = []byte(r.PromptFull)
	}
	if !r.resume && r.ReturnPatch != nil {
		files[filepath.Join(in, ReturnPatchFile)] = r.ReturnPatch
	}
	if r.Book != nil {
		files[filepath.Join(in, BookFileName)] = r.Book
	}
	if r.FollowUps != nil {
		files[filepath.Join(in, core.OpenFollowUpsFile)] = r.FollowUps
	}
	if r.CommitChecks != nil {
		files[filepath.Join(in, CommitChecksFileName)] = r.CommitChecks
	}
	if r.Agent.AuthMode == "codex_auth_json" {
		if err = os.MkdirAll(filepath.Join(auth, "codex"), 0700); err != nil {
			return
		}
		files[filepath.Join(auth, "codex", "auth.json")] = []byte(r.Credential)
	} else {
		files[filepath.Join(auth, "credential.json")] = []byte(core.JSON(map[string]string{"value": r.Credential}))
	}
	for p, b := range files {
		if err = os.WriteFile(p, b, 0600); err != nil {
			return
		}
	}
	if err = stageAttachment(in, r); err != nil {
		return
	}
	if err = stageSupplements(in, r); err != nil {
		return
	}
	if err = stageScreens(in, r); err != nil {
		return
	}
	if err = stageReturns(in, r); err != nil {
		return
	}
	// The dossier of a coordination (engine/dossier.go), already masked.
	for rel, data := range r.Dossier {
		if err = writeInput(filepath.Join(in, DossierDir), rel, data); err != nil {
			return
		}
	}
	if err = stageReader(in, r); err != nil {
		return
	}
	err = stageConfig(in, r)
	return
}

// secrets are the values masked in everything a run leaves: credential and test environment.
func (r Request) secrets() []string {
	return append(security.CredentialValues(r.Credential), r.testEnv.Values()...)
}

// stageAttachment extracts the demand's attachment into input/anexos: reference
// material outside the workspace, so it never enters the patch. A demand with an
// attachment never runs without it.
func stageAttachment(in string, r Request) error {
	if r.Demand.Attachment == nil && r.Attachment == "" {
		return nil
	}
	if r.Demand.Attachment == nil || r.Attachment == "" {
		return errors.New("anexo da demanda sem arquivo ou sem descrição")
	}
	if err := attachment.Extract(r.Attachment, filepath.Join(in, core.AttachmentsDir), *r.Demand.Attachment); err != nil {
		return fmt.Errorf("anexo da demanda: %w", err)
	}
	return nil
}

// collect finishes the streamed log, picks up a refreshed Codex session and validates the report.
// A report it cannot accept for its form comes back as a ReportRefusal, with the report read so
// far: the caller may reopen the session for the agent to correct it (repair.go).
func collect(root, out, auth string, stream *Stream, runErr error, r Request) (Result, error) {
	var result Result
	// The extracted attachment is a copy: the zip stays in the data directory.
	os.RemoveAll(filepath.Join(root, "input", core.AttachmentsDir))
	os.RemoveAll(filepath.Join(root, "input", core.PrerequisiteSupplementsDir))
	// So are the screens of the proposal and the images of the returns.
	os.RemoveAll(filepath.Join(root, "input", core.VisualDir))
	os.RemoveAll(filepath.Join(root, "input", core.ReturnsDir))
	// So is the repository guidance: the run records the commit it came from.
	os.RemoveAll(filepath.Join(root, "input", core.ConfigInputDir))
	os.RemoveAll(filepath.Join(root, "input", claudeSkillsDir))
	streamErr := stream.Close()
	// What the adapter said of the session is the controller's, not an artifact of the stage.
	result.Session = readSessionInfo(out)
	secrets := r.secrets()
	if r.Agent.AuthMode == "codex_auth_json" {
		if p, e := security.SafeFile(auth, "codex/auth.json"); e == nil {
			if info, e := os.Stat(p); e == nil && info.Size() <= 1<<20 {
				if b, e := os.ReadFile(p); e == nil && json.Valid(b) {
					result.RefreshedCredential = string(b)
					secrets = append(secrets, security.CredentialValues(string(b))...)
				}
			}
		}
	}
	if streamErr != nil {
		return result, streamErr
	}
	if e := finalRedact(root, secrets); e != nil {
		return result, e
	}
	if len(r.testEnv) > 0 {
		// Artifacts of the stage (robot logs, notes) may echo a test environment value.
		if e := RedactFiles(out, nil, secrets); e != nil {
			return result, e
		}
	}
	// The check of the environment of the product failed: the harness never started, and what
	// the adapter left says why, whatever the error of the job was (environment.go).
	if down := environmentFailure(r, runErr, out, secrets); down != nil {
		return result, down
	}
	if runErr != nil {
		// The VM can put a secret in an invalid filename or manifest line too,
		// so mask the complete diagnostic while preserving its typed cause.
		text := security.Redact(fmt.Sprintf("%v: %s", runErr, stream.Tail(3000)), secrets...)
		for _, secret := range secrets {
			if secret != "" {
				text = strings.ReplaceAll(text, secret, "[REDACTED]")
			}
		}
		return result, &maskedRunError{cause: runErr, text: text}
	}
	reportFile, err := security.SafeFile(out, "report.json")
	if err != nil {
		return result, Refused(errors.New("parecer ausente ou fora da pasta de artefatos"))
	}
	info, err := os.Stat(reportFile)
	if err != nil || info.Size() > 1<<20 {
		return result, Refused(errors.New("parecer ausente ou excede limite"))
	}
	b, err := os.ReadFile(reportFile)
	if err != nil {
		return result, Refused(errors.New("harness não produziu parecer estruturado"))
	}
	if err = json.Unmarshal(b, &result.Report); err != nil {
		return result, Refused(fmt.Errorf("parecer JSON inválido: %w", err))
	}
	clean := security.Redact(core.JSON(result.Report), secrets...)
	if err = json.Unmarshal([]byte(clean), &result.Report); err != nil {
		return result, Refused(errors.New("parecer contém credencial ou formato inválido"))
	}
	// What only the controller writes of a finding (decision 92) never comes from a report.
	core.ClearControllerFields(result.Report.FindingDetails)
	if err = os.WriteFile(filepath.Join(out, "report.json"), []byte(clean), 0600); err != nil {
		return result, err
	}
	// The check of the franchise of an account (probe.go) only had to be answered.
	if r.Probe {
		return result, nil
	}
	// A declaration nobody asked for is not a declaration: only the analysis, the development
	// and the review of a bug are asked (harnesses sometimes fill the field anyway).
	if r.Demand.Kind != core.Bug || r.Run.Stage == core.Testing {
		result.Report.BusinessRule = nil
	}
	// Nor is a proposal: only the analysis of an improvement writes one.
	if r.Demand.Kind != core.Improvement || r.Run.Stage != core.Analysis {
		result.Report.Proposal = nil
	}
	// Nor is a linked demand: only the analysis declares one (the engine keeps it only in an
	// approved analysis).
	if r.Run.Stage != core.Analysis {
		result.Report.LinkedDemand = nil
	}
	// Nor is a refusal: only the analysis of a product that turned it on refuses a request (decision
	// 117). Elsewhere a blocked report is the stop it always was.
	if r.Run.Stage != core.Analysis || !r.Refusal {
		result.Report.OutOfReach = nil
	}
	// Nor is the answer of a triage: only the triage of a card gives one.
	if r.Run.Stage != core.Triage {
		result.Report.Triage = nil
	}
	// Nor is the answer of a coordination: only the coordination of a stop gives one. A question about
	// the code answers in code_answer only, and is checked as such.
	if r.Run.Stage != core.Coordination || r.CodeQuestion {
		result.Report.Coordination = nil
	}
	if r.Arbitration == "" {
		result.Report.Arbitration = nil
	} else {
		result.Report.CodeAnswer, result.Report.Chat, result.Report.Triage = nil, nil, nil
		return result, Refused(ValidateArbitrationReport(result.Report, r.Arbitration))
	}
	if !r.CodeQuestion {
		result.Report.CodeAnswer = nil
	} else {
		result.Report.Chat, result.Report.Triage = nil, nil
		return result, Refused(core.ValidateCodeReport(result.Report))
	}
	// Nor is the answer of the chat: only a turn of a conversation gives one.
	if r.Run.Stage != core.Chat {
		result.Report.Chat = nil
	}
	if r.DeepTriage {
		// The rest of the report is checked by the engine, which says all its refusals at once.
		result.Report.Unverifiable = nil
		return result, Refused(core.ValidateDeepReport(result.Report))
	}
	// Only development, testing and review declare criteria the platform cannot verify; the analysis
	// too under the contract (decision 99), for the person to decide with its questions.
	if !core.DeclaresUnverifiable(r.Run.Stage) && !(r.Run.Stage == core.Analysis && contractPrompt(r.Demand, r.Run.Stage)) {
		result.Report.Unverifiable = nil
	}
	if r.RequirePrerequisites && core.IsStage(r.Run.Stage) && result.Report.Prerequisites == nil {
		return result, Refused(errors.New("parecer sem conferência estruturada dos pré-requisitos"))
	}
	if r.RequirePrerequisites && core.IsStage(r.Run.Stage) {
		// A new execution says what it did with each database; only older reports go without.
		for _, n := range result.Report.Prerequisites.Databases {
			if n.Status == "" {
				return result, Refused(errors.New("parecer sem o estado da conferência de uma base nos pré-requisitos"))
			}
		}
	}
	if err = findingArtifacts(out, result.Report); err != nil {
		return result, Refused(err)
	}
	if err = core.ValidateReport(r.Demand.Kind, r.Run.Stage, result.Report); err != nil || result.Report.Verdict != "passed" {
		return result, Refused(err)
	}
	// A visual proposal asked for and not validly delivered is not an approval; nor is a review
	// that does not show the comparison with the approved screens.
	if r.Run.Stage == core.Analysis && r.Demand.Kind == core.Improvement && r.Demand.VisualProposal {
		if result.Screens, err = visualScreens(out, result.Report.Proposal); err != nil {
			return result, Refused(fmt.Errorf("proposta visual pedida e não entregue de forma válida: %w", err))
		}
	}
	if n := len(deliveredScreens(r.Demand, core.Review)); r.Run.Stage == core.Review && n > 0 {
		return result, Refused(reviewComparison(out, result.Report, n))
	}
	return result, nil
}

type maskedRunError struct {
	cause error
	text  string
}

func (e *maskedRunError) Error() string { return e.text }
func (e *maskedRunError) Unwrap() error { return e.cause }
