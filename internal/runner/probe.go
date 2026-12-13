package runner

// Check of the franchise of an account (decision 57; engine/quota.go). A person asks the controller
// whether an account paused for its limit of use has use again: the answer is one run of the harness,
// as small as a run can be, with the credential and the model the account works with. It runs as a
// turn of the chat does: a Linux container, an empty scratch workspace, no test environment, no gate.
// Only the provider accepting or refusing the account matters; the report says nothing.

// ProbeSchema is the report of the check, in place of the schema of a stage: the least a harness can
// be asked for.
const ProbeSchema = `{"type":"object","additionalProperties":false,"required":["verdict","summary","findings"],"properties":{"verdict":{"type":"string","enum":["passed"]},"summary":{"type":"string"},"findings":{"type":"array","items":{"type":"string"}}}}`

// ProbePrompt is the prompt of the check: nothing to read, nothing to run.
const ProbePrompt = `Esta é uma verificação de disponibilidade da conta, não uma tarefa. Não leia arquivos, não rode comandos e não use nenhuma ferramenta. Responda agora, no schema JSON fornecido, com verdict "passed", summary "ok" e findings vazia.
`
