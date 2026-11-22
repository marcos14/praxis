package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/attachment"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// visualScreens validates the visual proposal an analysis left in out/proposta-visual: a
// readable manifest, 1 to core.MaxScreens screens, true PNG or JPEG images (by their first bytes)
// inside the folder, without links, within the size limits, and marks that point to impacts of
// the proposal. The screens come back with paths relative to out.
func visualScreens(out string, p *core.Proposal) ([]core.Screen, error) {
	dir := filepath.Join(out, core.VisualDir)
	file, err := security.SafeFile(dir, core.VisualManifest)
	if err != nil {
		return nil, fmt.Errorf("manifesto %s/%s ausente ou inválido", core.VisualDir, core.VisualManifest)
	}
	if info, err := os.Stat(file); err != nil || info.Size() > 256<<10 {
		return nil, errors.New("manifesto ausente ou maior que 256 KB")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var m struct {
		Screens []core.Screen `json:"screens"`
	}
	if err = json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("manifesto ilegível: %v", err)
	}
	if len(m.Screens) == 0 || len(m.Screens) > core.MaxScreens {
		return nil, fmt.Errorf("o manifesto precisa listar de 1 a %d telas (listou %d)", core.MaxScreens, len(m.Screens))
	}
	impacts := 0
	if p != nil {
		impacts = len(p.Impacts)
	}
	sizes := map[string]int64{}
	image := func(label, name string, required bool) (string, error) {
		if name == "" && !required {
			return "", nil
		}
		f, err := security.SafeFile(dir, name)
		if err != nil {
			return "", fmt.Errorf("%s: arquivo %q ausente, fora da pasta %s ou link (%v)", label, name, core.VisualDir, err)
		}
		ext, real := strings.ToLower(filepath.Ext(f)), attachment.FileImageExt(f)
		if ext == ".jpeg" {
			ext = ".jpg"
		}
		if (ext != ".png" && ext != ".jpg") || real != ext {
			return "", fmt.Errorf("%s: %q não é uma imagem PNG ou JPG verdadeira com a extensão do seu tipo", label, name)
		}
		info, err := os.Stat(f)
		if err != nil || info.Size() > core.MaxScreenImage {
			return "", fmt.Errorf("%s: %q excede %s", label, name, attachment.Size(core.MaxScreenImage))
		}
		rel, _ := filepath.Rel(out, f)
		rel = filepath.ToSlash(rel)
		sizes[rel] = info.Size()
		return rel, nil
	}
	screens := []core.Screen{}
	for i, s := range m.Screens {
		label := fmt.Sprintf("tela %d", i+1)
		s.Title, s.Description = strings.TrimSpace(s.Title), strings.TrimSpace(s.Description)
		if s.Title == "" || s.Description == "" || utf8.RuneCountInString(s.Title) > 200 || utf8.RuneCountInString(s.Description) > 1000 {
			return nil, fmt.Errorf("%s: informe title (até 200 caracteres) e description (até 1.000)", label)
		}
		if s.After == "" {
			return nil, fmt.Errorf("%s: a imagem after (depois) é obrigatória", label)
		}
		if s.After, err = image(label, s.After, true); err != nil {
			return nil, err
		}
		if s.Before, err = image(label, s.Before, false); err != nil {
			return nil, err
		}
		// Marks only annotate: a bad one never costs the whole analysis. One that points to no
		// impact or has no text is dropped, bad coordinates leave it as text, and the excess
		// beyond the limit is cut.
		marks := []core.Mark{}
		for _, mk := range s.Marks {
			mk.Text = strings.TrimSpace(mk.Text)
			if mk.N < 1 || mk.N > impacts || mk.Text == "" || len(marks) == core.MaxScreenMarks {
				continue
			}
			if r := []rune(mk.Text); len(r) > 500 {
				mk.Text = string(r[:500])
			}
			if mk.X == nil || mk.Y == nil || *mk.X < 0 || *mk.X > 100 || *mk.Y < 0 || *mk.Y > 100 {
				mk.X, mk.Y = nil, nil
			}
			marks = append(marks, mk)
		}
		s.Marks = marks
		screens = append(screens, s)
	}
	total := int64(0)
	for _, n := range sizes {
		total += n
	}
	if total > core.MaxScreenImages {
		return nil, fmt.Errorf("as imagens somam %s; o limite da proposta visual é %s", attachment.Size(total), attachment.Size(core.MaxScreenImages))
	}
	return screens, nil
}

// reviewComparison requires, in the approved review of an improvement with approved screens,
// evidence of the comparison: at least one evidence item per approved screen citing a final
// screen captured in out/homologacao-visual (a true PNG or JPEG image, not a link).
func reviewComparison(out string, r core.Report, screens int) error {
	dir := filepath.Join(out, core.ReviewVisual)
	cited := map[string]bool{}
	for _, e := range r.Evidence {
		artifact := strings.ReplaceAll(e.Artifact, `\`, "/")
		i := strings.Index(artifact, core.ReviewVisual+"/")
		if i < 0 {
			continue
		}
		name := strings.TrimSpace(artifact[i+len(core.ReviewVisual)+1:])
		f, err := security.SafeFile(dir, name)
		if err == nil && core.Contains([]string{".png", ".jpg"}, attachment.FileImageExt(f)) {
			cited[f] = true
		}
	}
	if len(cited) < screens {
		return fmt.Errorf("homologação aprovada sem a comparação com as telas aprovadas: capture a tela final de cada uma das %d tela(s) em %s (PNG ou JPG) e cite cada captura no artifact de uma evidência (%d citada(s))", screens, core.ReviewVisual, len(cited))
	}
	return nil
}

// deliveredScreens are the screens of the proposal a stage receives: the approved ones in
// development, testing and review (part of the request); the previous version in an analysis
// after a return.
func deliveredScreens(d core.Demand, s core.Stage) []core.Screen {
	if d.Proposal == nil || d.Kind != core.Improvement {
		return nil
	}
	if s == core.Analysis {
		if d.Approved() || len(d.ProposalReturns) == 0 {
			return nil
		}
	} else if !d.Approved() {
		return nil
	}
	return d.Proposal.Screens
}

// analysisReturns are the returns an analysis receives (returnedProposalSection), with their images.
func analysisReturns(d core.Demand, s core.Stage) []core.ProposalReturn {
	if s != core.Analysis || d.Kind != core.Improvement || d.Proposal == nil {
		return nil
	}
	return d.ProposalReturns
}

// stageScreens copies the screens a stage receives into input/proposta-visual, with a manifest in
// the format of the analysis (paths relative to the folder). A stage that should receive screens
// never runs without them.
func stageScreens(in string, r Request) error {
	screens := deliveredScreens(r.Demand, r.Run.Stage)
	if len(screens) == 0 {
		return nil
	}
	if r.Screens == "" {
		return errors.New("telas da proposta sem a pasta da execução que as produziu")
	}
	manifest := []core.Screen{}
	for _, s := range screens {
		for _, rel := range []string{s.Before, s.After} {
			if rel == "" {
				continue
			}
			src, err := security.SafeFile(r.Screens, rel)
			if err != nil {
				return fmt.Errorf("tela da proposta indisponível (%s): %w", rel, err)
			}
			if err = copyFile(src, filepath.Join(in, filepath.FromSlash(rel))); err != nil {
				return err
			}
		}
		s.Before, s.After = strings.TrimPrefix(s.Before, core.VisualDir+"/"), strings.TrimPrefix(s.After, core.VisualDir+"/")
		manifest = append(manifest, s)
	}
	return os.WriteFile(filepath.Join(in, core.VisualDir, core.VisualManifest), []byte(core.JSON(map[string]any{"screens": manifest})), 0600)
}

// stageReturns copies the images of the returns an analysis receives into input/devolucoes/N,
// N being the number of the return. An analysis never runs without them.
func stageReturns(in string, r Request) error {
	for i, ret := range analysisReturns(r.Demand, r.Run.Stage) {
		for _, img := range ret.Images {
			if r.Returns == "" || ret.ID == "" {
				return errors.New("imagens da devolução sem a pasta onde ficam")
			}
			src, err := security.SafeFile(r.Returns, ret.ID+"/"+img.Name)
			if err != nil {
				return fmt.Errorf("imagem da devolução %d indisponível (%s): %w", i+1, img.Name, err)
			}
			if err = copyFile(src, filepath.Join(in, core.ReturnsDir, fmt.Sprint(i+1), img.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	from, err := os.Open(src)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	if cerr := to.Close(); err == nil {
		err = cerr
	}
	return err
}

// stagePath is where a stage sees a file of its input or output folder ("input" or "out").
func stagePath(d core.Demand, folder, rel string) string {
	if d.Product.Windows() {
		return `C:\w\` + folder + `\` + strings.ReplaceAll(rel, "/", `\`)
	}
	return "/" + folder + "/" + rel
}

// screensList lists the screens of a proposal for a prompt, with the paths in input/proposta-visual
// and each mark with the impact it shows.
func screensList(d core.Demand, screens []core.Screen) string {
	var b strings.Builder
	for i, s := range screens {
		fmt.Fprintf(&b, "%d. %s: %s\n", i+1, s.Title, s.Description)
		if s.Before != "" {
			b.WriteString("   antes: " + stagePath(d, "input", s.Before) + "\n")
		} else {
			b.WriteString("   tela nova (sem antes)\n")
		}
		b.WriteString("   depois: " + stagePath(d, "input", s.After) + "\n")
		for _, m := range s.Marks {
			fmt.Fprintf(&b, "   marcação %d (impacto %d): %s\n", m.N, m.N, m.Text)
		}
	}
	return b.String()
}

// visualProposalNote asks the analysis of an improvement that asked for a visual proposal for the
// screens of the real application (full fidelity), produced on a copy of the workspace outside it.
func visualProposalNote(d core.Demand) string {
	out := stagePath(d, "out", core.VisualDir)
	how := "- Copie o workspace para uma pasta temporária fora dele (por exemplo, `cp -a /workspace /tmp/prototipo`; /tmp tem até 1 GB: deixe de fora o que for pesado e puder ser gerado de novo). Suba a aplicação a partir da cópia e capture a tela rodando no Chromium da imagem, pelo Playwright: um teste curto, escrito na cópia, que abre a tela e grava `await page.screenshot({ path: '/out/proposta-visual/depois-1.png', fullPage: true })`, rodado com `navegar executar` (veja o guia do navegar). O \"antes\" é a mesma tela capturada da aplicação atual, a partir de uma cópia intacta do workspace (por exemplo, /tmp/atual).\n"
	if d.Product.Windows() {
		how = "- Copie o workspace para uma pasta fora dele (por exemplo, `robocopy C:\\w\\workspace C:\\w\\prototipo /MIR`), monte ali o formulário proposto (.pas e .dfm, ou o equivalente do produto), compile com o toolchain da VM e capture a tela do programa rodando com o `robo`: `robo inspecionar --abrir <programa.exe>` grava um print de cada janela, e, numa suíte, a palavra-chave `Tirar Print` captura a tela depois de navegar até ela (veja C:\\w\\robo\\GUIA.md). Copie os prints para " + out + ". O \"antes\" é a mesma tela capturada do programa compilado a partir de uma cópia intacta do workspace (por exemplo, C:\\w\\atual). Feche os programas que abrir.\n"
	}
	return "\n\nPROPOSTA VISUAL\nO solicitante pediu proposta visual: além do texto, entregue as telas novas ou alteradas como imagens da aplicação real, com fidelidade total. Esboço, maquete desenhada ou HTML avulso não servem: a imagem precisa mostrar a tela que o produto vai exibir.\n" +
		"- Esta etapa continua sem poder alterar o workspace: o parecer é recusado se o código mudar. Monte o protótipo numa CÓPIA do workspace, fora dele, alterando só o necessário para a tela existir de verdade, com os componentes, o HTML, o CSS e os recursos do próprio produto.\n" +
		how +
		fmt.Sprintf("- Tela nova não tem \"antes\". No máximo %d telas; só PNG ou JPG, cada imagem até %s e todas juntas até %s.\n", core.MaxScreens, attachment.Size(core.MaxScreenImage), attachment.Size(core.MaxScreenImages)) +
		"- Grave as imagens e o manifesto em " + out + ", com nomes simples de arquivo, sem subpastas. O manifesto " + core.VisualManifest + " tem este formato:\n" +
		`{"screens":[{"title":"Nome da tela","description":"Uma frase com o que muda nela","before":"antes-1.png","after":"depois-1.png","marks":[{"n":1,"text":"Novo botão Exportar","x":82.5,"y":12}]}]}` + "\n" +
		"before é opcional; after é obrigatório. Cada marcação aponta, pelo número n, o item de impacts que ela mostra (1 é o primeiro impacto); x e y são a posição na imagem \"depois\", em porcentagem (0 a 100) a partir do canto superior esquerdo. Sem x e y, a marcação vale só como texto.\n" +
		"- Abra as imagens que gravou e confira que mostram a tela certa, inteira e legível, antes de concluir.\n" +
		"- A cópia de rascunho nunca entra na entrega: não copie nada dela para o workspace e apague-a ao terminar.\n" +
		"- Se não for possível mostrar a tela real (a aplicação não sobe, depende de serviço ou dado indisponível, a tela não pode ser capturada), use blocked explicando o impedimento, em vez de entregar esboço. Uma aprovação (passed) sem a proposta visual válida é recusada."
}

// noVisualNote is the only mention of screens when the visual proposal was not asked for.
const noVisualNote = " A proposta visual não foi pedida: se a mudança envolver tela nova ou alterada, não produza telas; apenas recomende no texto da proposta que se peça uma, se ela ajudar quem aprova."

// approvedScreensSection lists the approved screens in the approved proposal (part of the request).
func approvedScreensSection(d core.Demand, s core.Stage) string {
	screens := deliveredScreens(d, s)
	if len(screens) == 0 {
		return ""
	}
	return "\nTelas aprovadas (proposta visual), em " + stagePath(d, "input", core.VisualDir) + " com o manifesto " + core.VisualManifest + ". Elas também fazem parte do pedido; abra as imagens:\n" + strings.TrimRight(screensList(d, screens), "\n")
}

// approvedScreensNote tells development and testing how to use the approved screens.
func approvedScreensNote(d core.Demand, s core.Stage) string {
	if len(deliveredScreens(d, s)) == 0 {
		return ""
	}
	if s == core.Development {
		return " Siga também as telas aprovadas: cada tela entregue deve ficar como a imagem \"depois\" dela, salvo o que o pedido ou a proposta justificarem; a homologação compara as telas finais com as aprovadas."
	}
	return " As telas aprovadas fazem parte do pedido: use-as para derivar casos (campos, botões, colunas, mensagens e estados que elas mostram)."
}

// reviewVisualNote asks the review of an improvement with approved screens to open each screen in
// the delivered product, capture it and compare it with the approved one.
func reviewVisualNote(d core.Demand) string {
	screens := deliveredScreens(d, core.Review)
	if len(screens) == 0 {
		return ""
	}
	out := stagePath(d, "out", core.ReviewVisual)
	how := "Suba a aplicação entregue e capture cada tela com o Playwright do navegar: um teste curto, escrito numa pasta temporária fora do workspace, que abre a tela e grava `await page.screenshot({ path: '/out/homologacao-visual/tela-1.png', fullPage: true })`."
	if d.Product.Windows() {
		how = "Compile o produto entregue numa cópia fora do workspace (por exemplo, C:\\w\\homologacao) e capture cada tela com o robo (`robo inspecionar --abrir <programa.exe>`, ou `Tirar Print` numa suíte depois de navegar até ela), copiando os prints para " + out + "."
	}
	return fmt.Sprintf("\n\nCOMPARAÇÃO COM AS TELAS APROVADAS\nA proposta aprovada tem %d tela(s), listadas na PROPOSTA APROVADA. Abra no produto entregue cada uma delas, capture a tela final e compare com a imagem \"depois\" aprovada (abra as duas). %s Grave as capturas em %s, ao menos uma por tela. Diferença material em relação ao aprovado (campo, botão, coluna, texto, ordem ou comportamento visível que falta, sobra ou mudou) é defeito: changes_requested, com a tela, o que difere e o esperado, salvo o que o pedido ou a proposta justificarem (cite o trecho). Diferenças sem importância para o usuário (dados de exemplo, tamanho da janela, posição por resolução) não são defeito. No parecer aprovado, inclua em evidence um item por tela aprovada: criterion com o título da tela, action com como chegou até ela, result com o resultado da comparação e artifact com o caminho da captura em %s. Sem essas evidências a aprovação é recusada. Se não conseguir abrir ou capturar uma tela, use blocked explicando o motivo.", len(screens), how, out, core.ReviewVisual)
}

// returnImagesText lists, for one return, where its images are and asks the analyst to look at them.
func returnImagesText(d core.Demand, n int, ret core.ProposalReturn) string {
	if len(ret.Images) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Imagens enviadas com esta devolução:\n")
	for _, img := range ret.Images {
		b.WriteString("- " + stagePath(d, "input", fmt.Sprintf("%s/%d/%s", core.ReturnsDir, n, img.Name)) + "\n")
	}
	return b.String()
}
