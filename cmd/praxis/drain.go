package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/engine"
)

// The drain for a deployment, from the command line (engine/drain.go): "praxis drain" asks the
// controller that answers at PRAXIS_ADDR to start nothing new and waits until what runs ends, or the
// wait passes. It runs beside the controller (in the same container, or in another terminal on the
// same machine) and calls the API with the access key in PRAXIS_TOKEN, which needs the permission of
// the execution limits; the key never goes in a flag, so it stays out of the list of processes.

const drainUsage = `Uso: praxis drain [-espera 2h] [-sair] [-cancelar] [-url http://127.0.0.1:8095]

Põe o controlador em dreno para uma implantação: nada novo começa (etapas, coordenações,
triagens, provas, turnos de conversa) e o comando espera o que está em curso terminar, no
máximo pela espera dada. As demandas na fila continuam na fila. A chave de acesso vem de
PRAXIS_TOKEN e precisa da permissão "Limites de execução".

  -espera    espera máxima (de 1m a 24h; padrão 2h)
  -sair      o controlador se encerra quando o dreno termina (execução nativa)
  -cancelar  cancela o dreno em curso: o controlador volta a começar trabalho
  -url       endereço do controlador (padrão: o de PRAXIS_ADDR, em 127.0.0.1)
`

// drainPoll is the interval between two looks at the drain.
var drainPoll = 5 * time.Second

func drainCommand(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("drain", flag.ContinueOnError)
	flags.SetOutput(out)
	flags.Usage = func() { fmt.Fprint(out, drainUsage) }
	wait := flags.Duration("espera", 2*time.Hour, "")
	exit := flags.Bool("sair", false, "")
	cancel := flags.Bool("cancelar", false, "")
	base := flags.String("url", "", "")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("argumento inesperado: %s", flags.Arg(0))
	}
	if *base == "" {
		*base = localURL(env("PRAXIS_ADDR", "127.0.0.1:8095"))
	}
	token := strings.TrimSpace(os.Getenv("PRAXIS_TOKEN"))
	if token == "" {
		return errors.New("defina PRAXIS_TOKEN com uma chave de acesso que tenha a permissão “Limites de execução”")
	}
	c := drainClient{base: strings.TrimRight(*base, "/"), token: token, http: &http.Client{Timeout: 30 * time.Second}}
	if *cancel {
		if _, err := c.call("DELETE", "/api/v1/system/drain", nil); err != nil {
			return err
		}
		fmt.Fprintln(out, "Dreno cancelado: o controlador volta a começar trabalho.")
		return nil
	}
	if *wait < time.Minute || *wait > engine.DrainCeiling {
		return errors.New("-espera vai de 1m a 24h")
	}
	minutes := int(math.Ceil(wait.Minutes()))
	status, err := c.call("POST", "/api/v1/system/drain", map[string]any{"minutes": minutes, "exit": *exit})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Dreno pedido: nada novo começa; espera até %s.\n", localTime(status.Deadline))
	// The client gives up a little after the controller: the controller says when its wait passed.
	limit := time.Now().Add(time.Duration(minutes)*time.Minute + 2*time.Minute)
	last := -1
	for {
		if status.Running != last {
			fmt.Fprintf(out, "%s em curso%s.\n", runningText(status.Running), drainDetail(status))
			last = status.Running
		}
		switch {
		case status.Done && status.Exit:
			fmt.Fprintln(out, "Dreno concluído: nenhuma execução em curso. O controlador se encerra.")
			return nil
		case status.Done:
			fmt.Fprintln(out, "Dreno concluído: nenhuma execução em curso. O controlador pode ser encerrado (ele não começa nada novo enquanto isso).")
			return nil
		case status.Expired && status.Exit:
			fmt.Fprintf(out, "A espera venceu com %s em curso. O controlador se encerra e o que ainda roda será retomado do começo da etapa no próximo início.\n", runningText(status.Running))
			return nil
		case status.Expired:
			fmt.Fprintf(out, "A espera venceu com %s em curso. Ao encerrar o controlador, o que ainda roda será retomado do começo da etapa no próximo início.\n", runningText(status.Running))
			return nil
		case !status.Active:
			return errors.New("o dreno foi cancelado no controlador")
		case time.Now().After(limit):
			return errors.New("o controlador não concluiu o dreno no prazo")
		}
		time.Sleep(drainPoll)
		var system struct {
			Drain engine.DrainStatus `json:"drain"`
		}
		err := c.get("/api/v1/system", &system)
		var refused *net.OpError
		if err != nil && *exit && errors.As(err, &refused) {
			// Asked to end, the controller may be gone between two looks.
			fmt.Fprintln(out, "O controlador se encerrou.")
			return nil
		}
		if err != nil {
			return err
		}
		status = system.Drain
	}
}

type drainClient struct {
	base, token string
	http        *http.Client
}

func (c drainClient) call(method, path string, body any) (engine.DrainStatus, error) {
	var status engine.DrainStatus
	return status, c.do(method, path, body, &status)
}

func (c drainClient) get(path string, out any) error { return c.do("GET", path, nil, out) }

func (c drainClient) do(method, path string, body, out any) error {
	var in io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, in)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		var p struct {
			Error string `json:"error"`
		}
		json.Unmarshal(b, &p)
		if p.Error == "" {
			p.Error = res.Status
		}
		return fmt.Errorf("o controlador respondeu %d: %s", res.StatusCode, p.Error)
	}
	return json.Unmarshal(b, out)
}

// localURL is the address of the controller from the machine where it runs: one that listens on all
// the interfaces is called on 127.0.0.1.
func localURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func localTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("02/01 15:04")
}

func runningText(n int) string {
	switch n {
	case 0:
		return "Nenhuma execução"
	case 1:
		return "1 execução"
	}
	return fmt.Sprintf("%d execuções", n)
}

// drainDetail names what still runs, by kind.
func drainDetail(s engine.DrainStatus) string {
	parts := []string{}
	for _, k := range []struct {
		n         int
		one, many string
	}{
		{s.Stages, "etapa", "etapas"},
		{s.Coordinations, "coordenação", "coordenações"},
		{s.Triages, "triagem", "triagens"},
		{s.Proofs, "prova", "provas"},
		{s.Chats, "turno de conversa", "turnos de conversa"},
		{s.Boards, "leitura ou escrita de quadro", "leituras ou escritas de quadro"},
	} {
		switch {
		case k.n == 1:
			parts = append(parts, "1 "+k.one)
		case k.n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", k.n, k.many))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}
