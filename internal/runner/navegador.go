package runner

import (
	"context"
	"github.com/junsoft/orquestrador-harness/deploy"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
)

// Web navigation tests of Linux products: the navegar tool (deploy/navegador) and the live
// screen of the browser.
//
// The controller writes the tool next to each run and mounts it read-only at navegadorMount
// in every Linux container, stages and gates, the way Windows VMs receive the robo on every
// boot: changing the tool needs no new image. The image brings the heavy part (Node,
// @playwright/test, Chromium with its libraries, Xvnc) and a `navegar` launcher on the PATH.
//
// Live screen: in the containers of products with a navigation gate (stages and the browser
// gates), ORCH_TELA=1 makes navegar run the browser with a window on a virtual screen (Xvnc,
// listening only on 127.0.0.1 inside the container, refusing input from any client). The
// controller is its only viewer: it runs the bridge of the tool (ponte.cjs) with docker exec
// and speaks RFB over its stdin and stdout, with the same client and routes as the Windows VMs
// (screen.go). No port is published and no network is shared, so this works the same with the
// controller native on Windows and in a container.

const navegadorMount = "/opt/orchestrator/navegador"

// navegadorNote presents the tool in the prompt of Linux stages.
const navegadorNote = "\n\nTESTES DE NAVEGAÇÃO WEB (navegar)\nA plataforma traz uma ferramenta pronta para testar aplicações web: o comando `navegar` (Playwright com Chromium, já instalados na imagem padrão). Antes de escrever ou rodar um teste de navegação, leia o guia " + navegadorMount + "/GUIA.md. `navegar executar` roda as suítes Playwright do produto com a configuração da plataforma, que herda o playwright.config do produto (sem ele, informe a pasta das suítes e use --servidor e --url para subir a aplicação); mostra o andamento passo a passo e grava relatório HTML (relatorio/index.html, com trace e vídeo das falhas), resultado por caso (xunit.xml), resumo (resumo.txt e resumo.json) e prints em $ORCH_EVIDENCE (/out/navegar nesta etapa), que voltam como arquivos da execução. Testes de navegação web devem usar essa ferramenta, não navegação improvisada com scripts próprios. Cite os prints e o relatório como evidência; uma falha não é automaticamente defeito do produto: confira o print e a mensagem antes de concluir."

// webProduct reports whether a product has a navigation gate: its containers get a live screen.
func webProduct(p core.Product) bool {
	for _, c := range p.Checks {
		if c.Kind == "browser" {
			return true
		}
	}
	return false
}

// writeNavegador copies the tool (deploy/navegador, without its own tests) to dir, readable by
// the container user: it holds no secret.
func writeNavegador(dir string) error {
	return fs.WalkDir(deploy.Navegador, "navegador", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel("navegador", filepath.FromSlash(p))
		if err != nil {
			return err
		}
		target := filepath.Join(dir, rel)
		if d.IsDir() {
			if d.Name() == "tests" {
				return fs.SkipDir
			}
			return os.MkdirAll(target, 0755)
		}
		b, err := deploy.Navegador.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0644)
	})
}

// browserScreen makes the live screen of a Linux container watchable from the panel while it
// runs. Until navegar starts the virtual screen, the bridge fails and the panel waits.
func (d *Docker) browserScreen(name string, info ScreenInfo) func() {
	info.Source = "browser"
	return d.Screens.Add(info, func(ctx context.Context) (net.Conn, error) {
		return execConn(ctx, name)
	})
}

// execConn opens a connection to the VNC server inside a container through docker exec: the
// bridge relays its stdin and stdout to 127.0.0.1:5900 of the container. The returned end is a
// net.Pipe, so the deadlines of the VNC client work; closing it ends the bridge.
func execConn(ctx context.Context, name string) (net.Conn, error) {
	cmd := exec.Command("docker", "exec", "-i", name, "node", navegadorMount+"/ponte.cjs")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	local, remote := net.Pipe()
	go func() {
		io.Copy(stdin, remote)
		stdin.Close()
		cmd.Process.Kill()
	}()
	go func() {
		io.Copy(remote, stdout)
		remote.Close()
		cmd.Process.Kill()
		cmd.Wait()
	}()
	return local, nil
}
