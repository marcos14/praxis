# -*- coding: utf-8 -*-
"""Robot Framework library for testing Windows desktop programs through their screens.

    *** Settings ***
    Library    uirobot.UIRobot

    *** Test Cases ***
    Incluir um cliente
        Abrir Aplicação     Exemplo.exe
        Preencher Campo     Nome    Maria
        Clicar              Incluir
        Então Verificar Lista Contém    ListaClientes    Maria
        [Teardown]    Fechar Aplicação

Derived from junsoft.JunsoftLibrary of the QA team's RobotJunsoft: the keywords keep their
names in Portuguese so that existing suites migrate with little change. What belongs to one
product (login, opening a screen by its code, database checks) stays in the product's own
resources; this library only knows how to drive screens.

Controls are found by component name (from the .dfm of the sources), data field, label or
caption, or by a path such as ``PageControl1/TabCadastro/EditNome``,
``Window(TButton, &Sim, 1)`` or ``Processo(App)/Window(#32770, Aviso)``.
Every failure takes a screenshot, and so does every check step (``Então ...``, ``Verificar ...``).
"""
import datetime
import functools
import html
import json
import os
import re
import time

from robot.api import logger
from robot.api.deco import keyword, library
from robot.libraries.BuiltIn import BuiltIn
from robot.result import TestCase as ResultTest

from . import win32 as w
from .app import App, pids_by_name
from .dialogs import same_button
from .drivers import get_driver
from .errors import RobotError, wait_until
from .paths import is_path, match_text

AUTO_WAIT = 10   # seconds the actions wait for a control to exist
EDITABLE = re.compile(r'edit|combo|memo|mask|lookup|date|spin|check|radio', re.I)
CMP = {'cmpEqual': 0, 'cmpNotEqual': 1, 'cmpGreater': 2, 'cmpLess': 3, 'cmpGreaterOrEqual': 4, 'cmpLessOrEqual': 5,
       'cmpContains': 6, 'cmpNotContains': 7, 'cmpStartsWith': 8, 'cmpNotStartsWith': 9, 'cmpEndsWith': 10,
       'cmpNotEndsWith': 11, 'cmpMatches': 12, 'cmpNotMatches': 13}
THEN = re.compile(r'^(ent[aã]o|then)\s', re.I)
CHECK = re.compile(r'^(verificar|comparar)\b', re.I)


class StepFailure(AssertionError):
    """A check that did not hold: the test fails with the message, without a traceback."""
    ROBOT_SUPPRESS_NAME = True


def slug(txt):
    return re.sub(r'[^\w-]+', '_', str(txt), flags=re.A)[:50].strip('_') or 'print'


def _step(fn):
    """Known robot errors become test failures (no traceback); every failure takes a screenshot."""
    @functools.wraps(fn)
    def wrapped(self, *a, **k):
        self._failure_shot = False   # a keyword may take it earlier, while the evidence is on screen
        try:
            return fn(self, *a, **k)
        except (RobotError, w.ClickError) as e:
            if not self._failure_shot:
                self._failure_print()
            raise StepFailure(str(e)) from None
        except Exception:
            if not self._failure_shot:
                self._failure_print()
            raise
    return wrapped


@library(scope='GLOBAL', version='1.0', doc_format='TEXT', auto_keywords=False)
class UIRobot:
    __doc__ = __doc__
    ROBOT_LISTENER_API_VERSION = 3

    def __init__(self, driver='vcl', fontes=None, timeout=30):
        """``driver``: user interface technology (``vcl`` for Delphi). ``fontes``: folder with
        the .dfm files (default: the ROBO_FONTES variable, the demand workspace or the current
        folder). ``timeout``: seconds to wait for the program to open and for dialogs."""
        self.ROBOT_LIBRARY_LISTENER = self
        self.sources = fontes or os.environ.get('ROBO_FONTES') or os.environ.get('PRAXIS_WORKSPACE') or os.getcwd()
        self.driver = get_driver(driver, self.sources)
        self.timeout = float(timeout)
        self.app = None
        self.screen = 0
        self._shots = 0
        self._suite = self._test = ''
        self._failure_shot = False

    # ------------------------------------------------------------------ listener

    def start_suite(self, data, result):
        self._suite = result.name or data.name

    def start_test(self, data, result):
        self._test = result.name or data.name

    def end_test(self, data, result):
        self._test = ''

    def end_keyword(self, data, result):
        """Screenshot after each check step: ``Então``/``Then`` anywhere, and ``Verificar``/
        ``Comparar`` called directly by the test."""
        if result.status != 'PASS' or not self.app or not self.app.alive():
            return
        name = result.name or ''
        written = getattr(data, 'name', '') or ''
        at_test = isinstance(getattr(result, 'parent', None), ResultTest) and getattr(result, 'type', '') == 'KEYWORD'
        if THEN.match(written) or (at_test and (CHECK.match(name) or THEN.match(name))):
            self._print(written or name, 'conferência')

    def close(self):
        """End of the execution: never leaves the program under test open."""
        if self.app:
            try:
                self._close_app('fim da execução')
            except Exception:
                pass

    # ------------------------------------------------------------------ support

    def _output_dir(self):
        try:
            return BuiltIn().get_variable_value('${OUTPUT DIR}') or os.getcwd()
        except Exception:
            return os.getcwd()

    def _print(self, label, reason='passo'):
        """Screenshot into prints/ of the output folder, shown in log.html and indexed in prints.jsonl."""
        out = self._output_dir()
        self._shots += 1
        name = f'{self._shots:03d}_{slug(self._test or self._suite)}_{slug(label)}.png'
        rel = 'prints/' + name
        try:
            if self.app and self.app.alive():
                front = self.app.windows()
                if front:
                    w.bring_to_front(front[0], self.app.pid, 2)
                    w.sleep_ms(200)
            w.screenshot(os.path.join(out, 'prints', name))
        except Exception as e:
            logger.warn(f'Não tirei o print ({label}): {e}')
            return ''
        logger.info(f'<a href="{rel}"><img src="{rel}" width="800" alt="{html.escape(name)}"></a><br>{html.escape(str(label))}', html=True)
        try:
            with open(os.path.join(out, 'prints.jsonl'), 'a', encoding='utf-8') as f:
                f.write(json.dumps({'suite': self._suite, 'caso': self._test, 'passo': str(label), 'motivo': reason, 'arquivo': rel}, ensure_ascii=False) + '\n')
        except OSError:
            pass
        return os.path.join(out, 'prints', name)

    def _failure_print(self):
        self._failure_shot = True
        self._print('FALHA', 'falha')

    def _pid(self, name):
        n = str(name).strip()
        if self.app and (n.lower() in ('', '*', 'app', 'aplicacao', 'aplicação') or n.lower() == self.app.name.lower()):
            return self.app.pid
        found = pids_by_name(n)
        return found[0] if found else 0

    def _require_app(self):
        if not self.app or not self.app.alive():
            raise RobotError("Nenhuma aplicação aberta pelo robô: use antes 'Abrir Aplicação' ou 'Conectar Aplicação'.")
        return self.app

    def _screens(self):
        return [h for h in self._require_app().windows() if not self.driver.is_dialog(h)]

    def _screen(self):
        """The current screen. When it closed (a form that was confirmed), the front window of
        the program becomes the current screen."""
        if self.screen and w.exists(self.screen) and w.visible(self.screen):
            return self.screen
        screens = self._screens()
        if not screens:
            raise RobotError('O programa não tem nenhuma tela aberta.')
        if self.screen:
            logger.info(f'A tela atual fechou; agora a tela atual é {self._describe(screens[0])}.')
        self.screen = screens[0]
        return self.screen

    @staticmethod
    def _describe(h):
        return f'{w.class_name(h)} "{w.text(h)}"'

    def _element(self, key, timeout=AUTO_WAIT):
        end = time.time() + float(timeout)
        while True:
            el = self.driver.find(self._screen(), key, self._pid)
            if el and el.exists():
                return el
            if time.time() >= end:
                raise RobotError(f'Controle "{key}" não encontrado na tela {self._describe(self._screen())} '
                                 f'(esperei {float(timeout):g} s). Veja os nomes com: robo inspecionar')
            self.driver.forget()
            time.sleep(0.4)

    def _text(self, key):
        return self._element(key).text()

    def _enabled(self, key):
        try:
            return self._element(key).enabled()
        except RobotError:
            button = self._toolbar_button(key, required=False)
            if button:
                return button.enabled()
            raise

    def _toolbar_button(self, key, required=True):
        buttons, k = self.driver.toolbar_buttons(self._screen()), str(key).lower()
        for rule in (lambda b: b.name.lower() == k, lambda b: f'<{k}>' in b.hint.lower(), lambda b: k in b.hint.lower()):
            found = next((b for b in buttons if rule(b)), None)
            if found:
                return found
        if required:
            raise RobotError(f'Botão de barra "{key}" não encontrado. Disponíveis: {", ".join(b.name for b in buttons) or "nenhum"}')
        return None

    def _focus_screen(self, screen):
        """Brings the program forward with the keyboard focus inside the screen."""
        if not w.bring_to_front(screen, self.app.pid if self.app else None):
            raise RobotError('Não consegui trazer o programa para a frente: outra janela tomou o foco.')
        p = w.parent(screen)
        if p and w.class_name(p) == 'MDIClient':
            w.send(p, w.C.WM_MDIACTIVATE, screen, 0)
        if not w.focus_inside(screen):
            w.focus_keyboard(screen)

    def _dialog(self, timeout, title='*'):
        """The first open dialog of the program within timeout seconds, or None."""
        app = self._require_app()
        end = time.time() + float(timeout)
        while True:
            for h in app.windows():
                if self.driver.is_dialog(h) and match_text(title, w.text(h)):
                    w.sleep_ms(300)
                    return self.driver.dialog(h)
            if time.time() >= end:
                return None
            time.sleep(0.25)

    @staticmethod
    def _safe_button(dialog):
        """The answer that confirms nothing: Não, Cancelar, OK, or the first button."""
        buttons = dialog.buttons
        for wanted in ('Não', 'Cancelar', 'OK'):
            found = next((b for b in buttons if same_button(wanted, b)), None)
            if found:
                return found
        return buttons[0] if buttons else 'OK'

    def _close_app(self, reason):
        app = self.app
        self.app, self.screen = None, 0
        open_dialog = None
        try:
            if app.alive():
                d = next((h for h in app.windows() if self.driver.is_dialog(h)), None)
                open_dialog = d and self._describe(d)
        except Exception:
            pass
        app.close()
        logger.info(f'Fechamento da aplicação ({reason}): ' + '; '.join(
            ([f'havia uma mensagem aberta: {open_dialog}'] if open_dialog else []) + app.actions))

    @staticmethod
    def _find_row(rows, value):
        v = str(value).strip().lower()
        for i, row in enumerate(rows):
            if any(str(c).strip().lower() == v for c in row):
                return i
        for i, row in enumerate(rows):
            if v in ' | '.join(row).lower():
                return i
        return -1

    @staticmethod
    def _show_rows(rows, limit=10):
        if not rows:
            return '(lista vazia)'
        shown = '; '.join(' | '.join(r) for r in rows[:limit])
        return shown + (f' ... (+{len(rows) - limit})' if len(rows) > limit else '')

    # ------------------------------------------------------------------ program and screens

    @keyword('Abrir Aplicação')
    @_step
    def abrir_aplicacao(self, executavel, *argumentos, pasta=None, janela=None, ambiente=None, timeout=None):
        """Abre o programa e espera a primeira janela, que vira a tela atual.

        ``executavel``: caminho do .exe (relativo à pasta atual). ``argumentos``: argumentos de
        linha de comando. ``pasta``: pasta de trabalho (padrão: a do executável). ``janela``:
        classe, nome do form ou título (curingas) da janela principal, quando o programa abre
        outra antes. ``ambiente``: variáveis de ambiente, como dicionário ou ``A=1;B=2``.
        Se o robô já tinha um programa aberto, ele é fechado antes. Devolve o PID."""
        if self.app:
            self._close_app('Abrir Aplicação fecha o anterior')
        limit = float(timeout or self.timeout)
        self.app = App.start(executavel, argumentos, pasta, ambiente, limit)
        self.driver.forget()
        if janela:
            self.screen = wait_until(lambda: next((h for h in self._screens() if self.driver.screen_matches(h, janela)
                                                   or w.text(h).lower() == str(janela).lower()), 0), limit, 0.3, f'a janela {janela}')
        else:
            self.screen = wait_until(lambda: (self._screens() or [0])[0], limit, 0.3, 'a janela principal')
        logger.info(f'Aberto {self.app.exe} (PID {self.app.pid}); tela atual {self._describe(self.screen)}')
        return self.app.pid

    @keyword('Conectar Aplicação')
    @_step
    def conectar_aplicacao(self, processo):
        """Passa a controlar um programa já aberto, pelo PID ou pelo nome do executável."""
        p = str(processo).strip()
        pid = int(p) if p.isdigit() else next(iter(pids_by_name(p)), 0)
        if not pid or not w.process_alive(pid):
            raise RobotError(f'Processo não encontrado: {processo}')
        self.app, self.screen = App(pid, w.process_exe(pid)), 0
        self.driver.forget()
        logger.info(f'Conectado a {self.app.exe} (PID {pid}); tela atual {self._describe(self._screen())}')
        return pid

    @keyword('Fechar Aplicação')
    def fechar_aplicacao(self):
        """Fecha o programa aberto pelo robô (use no teardown). Se ele não fechar em 10 s, o
        processo é encerrado; mensagens abertas no fechamento ficam registradas no log."""
        if self.app:
            self._close_app('Fechar Aplicação')

    @keyword('Aguardar Tela')
    @_step
    def aguardar_tela(self, tela, timeout=15):
        """Espera a janela aparecer e faz dela a tela atual.

        ``tela``: classe (``TFormCliente``), nome do form no .dfm (``FormCliente``), título
        (curingas ``*`` e ``?``) ou caminho (``Window(MDIClient, , 1)/FormCliente``,
        ``Processo(App)/FormCliente``). Também acha telas internas (MDI)."""
        key = str(tela).strip()

        def found():
            if is_path(key):
                el = self.driver.find(self.screen if self.screen and w.exists(self.screen) else 0, key, self._pid)
                h = el.window() if el else 0
                return h if h and w.visible(h) else 0
            candidates = self._screens()
            for h in list(candidates):
                for mdi in (c for c in w.children(h) if w.class_name(c) == 'MDIClient'):
                    candidates += [c for c in w.children(mdi) if w.visible(c)]
            return next((h for h in candidates if self.driver.screen_matches(h, key) or w.text(h).lower() == key.lower()), 0)
        self.screen = wait_until(found, timeout, 0.3, f'a tela {tela}')
        self.driver.forget()
        logger.info(f'Tela atual: {self._describe(self.screen)}')

    @keyword('Fechar Tela')
    @_step
    def fechar_tela(self, tela=None):
        """Fecha a tela atual (ou a do caminho) como pelo X da janela."""
        if tela:
            self._element(tela).close()
        else:
            screen = self._screen()
            w.post(screen, w.C.WM_CLOSE)
            w.sleep_ms(800)
            self.screen = 0
        self.driver.forget()

    @keyword('Verificar Tela Aberta')
    @_step
    def verificar_tela_aberta(self, mensagem=None):
        """Passa se a tela atual continua aberta."""
        if not self.screen or not w.exists(self.screen) or not w.visible(self.screen):
            raise StepFailure(mensagem or 'A tela atual fechou.')

    @keyword('Verificar Tela Fechada')
    @_step
    def verificar_tela_fechada(self, timeout=10):
        """Passa se a tela atual fechar (espera até ``timeout`` segundos)."""
        h = self.screen
        if h:
            wait_until(lambda: not (w.exists(h) and w.visible(h)), timeout, 0.3, 'a tela atual fechar')
        self.screen = 0

    @keyword('Verificar Título Da Tela')
    @_step
    def verificar_titulo_da_tela(self, esperado):
        """Passa se o título da tela atual CONTÉM o esperado (sem diferenciar maiúsculas)."""
        title = w.text(self._screen())
        if str(esperado).lower() not in title.lower():
            raise StepFailure(f'O título é "{title}"; esperado conter "{esperado}"')
        logger.info(f'Título: "{title}"')

    # ------------------------------------------------------------------ actions

    @keyword('Preencher Campo')
    @_step
    def preencher_campo(self, campo, texto):
        """Seleciona o conteúdo do campo, digita o texto e sai com TAB (dispara as validações da
        tela). Em combos de lista, escolhe o item pela legenda. Falha se o campo estiver
        desabilitado ou se o foco do teclado não for para ele."""
        el = self._element(campo)
        if not el.enabled():
            raise StepFailure(f'O campo "{campo}" está DESABILITADO.')
        typed = el.fill(texto)
        logger.info(f'Texto do campo depois de digitar: "{typed}"')

    @keyword('Digitar')
    @_step
    def digitar(self, objeto, *teclas):
        """Digita no objeto no formato de teclas do TestComplete: ``123[Enter]``, ``^a``
        (Ctrl+A), ``[F5]``, ``~f`` (Alt+F), ``![Tab]`` (Shift+Tab); ``^^ ~~ !! [[`` = o próprio
        caractere. As células são juntadas: ``Digitar    EditCodigo    ${codigo}    [Enter]``.
        Objeto vazio (``${EMPTY}``) digita na tela atual."""
        seq = w.tc_keys(''.join(str(t) for t in teclas))
        if not str(objeto).strip():
            self._focus_screen(self._screen())
            w.type_keys(seq, 25)
            w.sleep_ms(250)
        else:
            self._element(objeto).type_keys(seq)
        self.driver.forget()

    @keyword('Clicar')
    @_step
    def clicar(self, botao):
        """Clique real do mouse no botão ou controle (nome, legenda ou caminho). Recusa clicar
        num controle desabilitado ou coberto por outra janela."""
        el = self._element(botao)
        if not el.enabled():
            raise StepFailure(f'"{botao}" está DESABILITADO.')
        el.click()
        w.sleep_ms(400)

    @keyword('Duplo Clique')
    @_step
    def duplo_clique(self, objeto):
        """Dois cliques reais do mouse no controle."""
        self._element(objeto).click(double=True)
        w.sleep_ms(400)

    @keyword('Clicar Botão')
    @_step
    def clicar_botao(self, botao):
        """Clica num botão sem usar o mouse (BM_CLICK), sem esperar o programa responder.
        Serve para botões de diálogo e para botões cobertos."""
        self._element(botao).press()
        w.sleep_ms(500)

    @keyword('Clicar Sem Esperar')
    @_step
    def clicar_sem_esperar(self, botao):
        """Igual a ``Clicar Botão``: dispara o clique e segue. Use quando o clique abre uma
        janela modal (mensagem, confirmação) que o passo seguinte vai responder."""
        self._element(botao).press()
        w.sleep_ms(500)

    @keyword('Clicar Na Barra')
    @_step
    def clicar_na_barra(self, botao):
        """Clica num ícone de barra de ferramentas (TToolBar) pelo nome do botão, pelo atalho
        da dica (``F5``) ou por parte da dica."""
        b = self._toolbar_button(botao)
        if not b.enabled():
            raise StepFailure(f'O botão de barra {b.name} ({b.hint}) está DESABILITADO.')
        b.click()
        w.sleep_ms(400)

    @keyword('Pressionar Tecla')
    @_step
    def pressionar_tecla(self, teclas):
        """Envia teclas à tela atual: ``{ENTER}``, ``{ESC}``, ``{TAB}``, ``{F5}``, ``^s``
        (Ctrl+S), ``%a`` (Alt+A), ``+{TAB}`` (Shift+Tab). Uma tecla simples vai direto para o
        controle com foco na tela, sem esperar a resposta do programa."""
        screen = self._screen()
        self._focus_screen(screen)
        m = re.fullmatch(r'\{(\w+)\}', str(teclas).strip())
        vk = w.vk_of(m.group(1)) if m else None
        if vk and m.group(1).upper() not in ('BACKSPACE', 'BS', 'BKSP', 'SPACE'):
            target = w.focused(screen)
            if not w.is_descendant(screen, target):
                target = screen
            w.post(target, w.C.WM_KEYDOWN, vk, 0x00000001)
            w.post(target, w.C.WM_KEYUP, vk, 0xC0000001)
        else:
            w.type_keys(str(teclas), 50)
        w.sleep_ms(600)
        self.driver.forget()

    @keyword('Abrir Aba')
    @_step
    def abrir_aba(self, legenda):
        """Abre a aba da tela atual pela legenda (com ou sem &)."""
        screen = self._screen()
        seen = []
        for refresh in (False, True):
            for c in self.driver.controls(screen, refresh):
                if not re.search(r'PageControl|TabControl', c.cls) or not c.visible():
                    continue
                el = self.driver.wrap(c.handle, c.name or c.cls)
                tabs = el.tabs()
                seen += tabs
                if any(re.sub(r'[&:]', '', t).strip().lower() == re.sub(r'[&:]', '', str(legenda)).strip().lower() for t in tabs):
                    el.select_tab(legenda)
                    return
        raise StepFailure(f'A aba "{legenda}" não foi encontrada na tela. Abas: {", ".join(dict.fromkeys(seen)) or "nenhuma"}')

    @keyword('Clicar Na Aba')
    @_step
    def clicar_na_aba(self, objeto, legenda):
        """Abre a aba ``legenda`` do controle de abas ``objeto`` (quando há mais de um na tela)."""
        self._element(objeto).select_tab(legenda)

    @keyword('Selecionar Linha')
    @_step
    def selecionar_linha(self, lista, texto):
        """Clica na linha da lista que tem uma coluna igual a ``texto`` (ou que contém o texto)."""
        el = self._element(lista)
        rows = el.rows()
        i = self._find_row(rows, texto)
        if i < 0:
            raise StepFailure(f'Nenhuma linha de {lista} tem "{texto}". Linhas: {self._show_rows(rows)}')
        el.select_row(i)
        logger.info(f'Linha {i + 1}: {" | ".join(rows[i])}')

    @keyword('Responder Diálogo')
    @_step
    def responder_dialogo(self, botao, dialogo='*'):
        """Clica no botão (pelo texto, ex.: ``&Sim``) do diálogo cujo título é ``dialogo``
        (curingas ``*`` e ``?``). Espera o diálogo aparecer."""
        d = self._dialog(max(15.0, self.timeout), dialogo)
        if not d:
            raise StepFailure(f'O diálogo "{dialogo}" não apareceu.')
        d.respond(botao)

    # ------------------------------------------------------------------ reading and waiting

    @keyword('Ler Texto')
    @_step
    def ler_texto(self, objeto):
        """Devolve o texto do controle. Ex.: ``${nome}=    Ler Texto    EditNome``."""
        return self._text(objeto)

    @keyword('Ler Linhas')
    @_step
    def ler_linhas(self, lista):
        """Devolve as linhas de uma lista (TListView, TListBox, combo): uma lista de colunas por
        linha. Ex.: ``${linhas}=    Ler Linhas    ListaClientes`` e ``${linhas}[0][1]``.
        Grades desenhadas pelo programa (TDBGrid, TStringGrid) não expõem o conteúdo."""
        rows = self._element(lista).rows()
        logger.info(f'{len(rows)} linha(s): {self._show_rows(rows)}')
        return rows

    @keyword('Elemento Existe')
    def elemento_existe(self, objeto):
        """Devolve True se o controle existe agora (não espera)."""
        try:
            el = self.driver.find(self._screen(), objeto, self._pid)
            return bool(el and el.exists())
        except Exception:
            return False

    @keyword('Aguardar Elemento')
    @_step
    def aguardar_elemento(self, objeto, timeout=15):
        """Espera o controle existir e aparecer na tela."""
        def shown():
            self.driver.forget()
            el = self.driver.find(self._screen(), objeto, self._pid)
            return el and el.exists() and el.visible()
        wait_until(shown, timeout, 0.5, str(objeto))

    @keyword('Aguardar')
    def aguardar(self, segundos=1):
        """Espera alguns segundos."""
        time.sleep(float(segundos or 1))

    # ------------------------------------------------------------------ checks

    @keyword('Verificar Habilitado')
    @_step
    def verificar_habilitado(self, objeto):
        """Passa se o campo ou botão estiver HABILITADO."""
        if not self._enabled(objeto):
            raise StepFailure(f'{objeto} está DESABILITADO; esperado habilitado')

    @keyword('Verificar Desabilitado')
    @_step
    def verificar_desabilitado(self, objeto):
        """Passa se o campo ou botão estiver DESABILITADO (cinza)."""
        if self._enabled(objeto):
            raise StepFailure(f'{objeto} está HABILITADO; esperado desabilitado')

    @keyword('Verificar Texto Do Campo')
    @_step
    def verificar_texto_do_campo(self, campo, esperado):
        """Passa se o texto do campo CONTÉM o esperado (sem diferenciar maiúsculas)."""
        current = self._text(campo)
        if str(esperado).lower() not in current.lower():
            raise StepFailure(f'O texto de {campo} é "{current}"; esperado conter "{esperado}"')
        logger.info(f'Texto: "{current}"')

    @keyword('Verificar Campo Preenchido')
    @_step
    def verificar_campo_preenchido(self, campo):
        """Passa se o campo NÃO estiver vazio."""
        current = self._text(campo).strip()
        if not current:
            raise StepFailure(f'{campo} está VAZIO; esperado preenchido')
        logger.info(f'Texto: "{current}"')

    @keyword('Verificar Campo Vazio')
    @_step
    def verificar_campo_vazio(self, campo):
        """Passa se o campo estiver vazio."""
        current = self._text(campo).strip()
        if current:
            raise StepFailure(f'{campo} tem "{current}"; esperado vazio')

    @keyword('Verificar Lista Contém')
    @_step
    def verificar_lista_contem(self, lista, texto):
        """Passa se alguma linha da lista tiver uma coluna igual a ``texto`` ou contiver o texto."""
        rows = self._element(lista).rows()
        if self._find_row(rows, texto) < 0:
            raise StepFailure(f'Nenhuma linha de {lista} tem "{texto}". Linhas: {self._show_rows(rows)}')
        logger.info(f'Linhas: {self._show_rows(rows)}')

    @keyword('Verificar Lista Não Contém')
    @_step
    def verificar_lista_nao_contem(self, lista, texto):
        """Passa se nenhuma linha da lista tiver ``texto``."""
        rows = self._element(lista).rows()
        i = self._find_row(rows, texto)
        if i >= 0:
            raise StepFailure(f'A linha {i + 1} de {lista} tem "{texto}": {" | ".join(rows[i])}')
        logger.info(f'Linhas: {self._show_rows(rows)}')

    @keyword('Verificar Quantidade De Linhas')
    @_step
    def verificar_quantidade_de_linhas(self, lista, quantidade):
        """Passa se a lista tiver exatamente ``quantidade`` linhas."""
        rows = self._element(lista).rows()
        if len(rows) != int(quantidade):
            raise StepFailure(f'{lista} tem {len(rows)} linha(s); esperado {int(quantidade)}. Linhas: {self._show_rows(rows)}')

    @keyword('Verificar Sem Mensagem')
    @_step
    def verificar_sem_mensagem(self, segundos=3):
        """Espera alguns segundos e passa se NENHUMA mensagem apareceu. Se aparecer, falha e
        fecha a mensagem sem confirmar nada (Não, Cancelar ou OK)."""
        d = self._dialog(float(segundos or 3))
        if d:
            text = d.text
            self._failure_print()
            d.respond(self._safe_button(d))
            raise StepFailure(f'Esperava nenhuma mensagem, mas apareceu "{text}" ({d.title})')

    @keyword('Ler Mensagem')
    def ler_mensagem(self, segundos=3):
        """Devolve o texto da mensagem que aparecer em até ``segundos`` (vazio se nenhuma). Não fecha."""
        d = self._dialog(float(segundos or 3))
        return d.text if d else ''

    @keyword('Verificar Mensagem')
    @_step
    def verificar_mensagem(self, esperado, timeout=5):
        """Passa se aparecer uma mensagem que CONTÉM o esperado (não fecha a mensagem)."""
        d = self._dialog(float(timeout))
        if not d:
            raise StepFailure(f'Nenhuma mensagem apareceu; esperava "{esperado}"')
        if str(esperado).lower() not in d.text.lower():
            raise StepFailure(f'A mensagem foi "{d.text}"; esperava conter "{esperado}"')
        logger.info(f'Mensagem ({d.title}): "{d.text}"; botões: {", ".join(d.buttons)}')

    @keyword('Responder Mensagem')
    @_step
    def responder_mensagem(self, botao='OK'):
        """Clica num botão da mensagem aberta: OK, Sim, Não, Cancelar (vale também o nome em inglês)."""
        d = self._dialog(5)
        if not d:
            raise StepFailure('Nenhuma mensagem aberta para responder')
        d.respond(botao or 'OK')
        logger.info(f'Respondido "{botao or "OK"}" em "{d.title}"')

    @keyword('Fechar Mensagens Abertas')
    @_step
    def fechar_mensagens_abertas(self):
        """Fecha as mensagens que ficaram abertas (o caso falhou no meio), respondendo Não,
        Cancelar ou OK para não confirmar nada sem querer."""
        if not self.app or not self.app.alive():
            return
        for _ in range(5):
            d = self._dialog(1)
            if not d:
                return
            button = self._safe_button(d)
            d.respond(button)
            logger.info(f'Fechada a mensagem "{d.title}" ({button})')

    @keyword('Verificar Campos Da Tela Desabilitados')
    @_step
    def verificar_campos_da_tela_desabilitados(self):
        """Passa se TODOS os campos visíveis da tela estiverem desabilitados (tela em consulta)."""
        fields = [c for c in self.driver.controls(self._screen(), True) if c.visible() and EDITABLE.search(c.cls)]
        if not fields:
            raise StepFailure('Nenhum campo visível encontrado')
        on = [c.name or c.label or c.cls for c in fields if c.enabled()]
        if on:
            raise StepFailure(f'Campos HABILITADOS (deviam estar cinza): {", ".join(on)}')
        logger.info(f'{len(fields)} campos, todos desabilitados')

    @keyword('Navegar Em Todas As Abas')
    @_step
    def navegar_em_todas_as_abas(self):
        """Abre cada aba da tela atual e falha se alguma mostrar mensagem."""
        screen = self._screen()
        tab_controls = [c for c in self.driver.controls(screen, True) if re.search(r'PageControl|TabControl', c.cls) and c.visible()]
        if not tab_controls:
            raise StepFailure('Nenhum controle de abas na tela')
        seen = []
        for c in tab_controls:
            el = self.driver.wrap(c.handle, c.name or c.cls)
            for caption in el.tabs():
                el.select_tab(caption)
                d = self._dialog(1.5)
                if d:
                    text = d.text
                    self._failure_print()
                    d.respond(self._safe_button(d))
                    raise StepFailure(f'Ao abrir a aba "{caption}" apareceu a mensagem "{text}"')
                seen.append(caption.replace('&', ''))
        logger.info(f'Abas abertas sem mensagem: {", ".join(seen)}')

    @keyword('Comparar')
    @_step
    def comparar(self, atual, condicao, esperado, diferencia_maiusculas=True):
        """Compara e falha se não bater (o aqObject.CompareProperty do TestComplete).

        ``condicao``: cmpEqual, cmpNotEqual, cmpGreater, cmpLess, cmpGreaterOrEqual,
        cmpLessOrEqual, cmpContains, cmpNotContains, cmpStartsWith, cmpNotStartsWith,
        cmpEndsWith, cmpNotEndsWith, cmpMatches, cmpNotMatches. Números são comparados como números."""
        case = str(diferencia_maiusculas).strip().lower() not in ('false', 'nao', 'não', '0', '')
        cond = CMP.get(str(condicao).strip())
        if cond is None:
            cond = int(condicao) if str(condicao).strip().isdigit() else None
        if cond is None or not 0 <= cond <= 13:
            raise StepFailure(f'Condição de comparação desconhecida: {condicao}')

        def norm(v):
            s = '' if v is None else str(v).strip()
            return s if case else s.lower()
        a, b = norm(atual), norm(esperado)
        try:
            na, nb, numeric = float(a), float(b), a != '' and b != ''
        except ValueError:
            na = nb = 0
            numeric = False
        x, y = (na, nb) if numeric else (a, b)
        ok = {0: x == y, 1: x != y, 2: x > y, 3: x < y, 4: x >= y, 5: x <= y, 6: b in a, 7: b not in a,
              8: a.startswith(b), 9: not a.startswith(b), 10: a.endswith(b), 11: not a.endswith(b),
              12: re.search(str(esperado), str(atual)) is not None, 13: re.search(str(esperado), str(atual)) is None}[cond]
        name = next((k for k, v in CMP.items() if v == cond), str(condicao))
        if not ok:
            raise StepFailure(f'Comparação falhou ({name}): valor "{atual}", esperado "{esperado}"')
        logger.info(f'Conferido ({name}): "{atual}" / "{esperado}"')

    # ------------------------------------------------------------------ other

    @keyword('Tirar Print')
    def tirar_print(self, nome='print'):
        """Tira um print da tela inteira e põe no log. Devolve o caminho do arquivo."""
        return self._print(nome, 'pedido')

    @keyword('Data Formatada')
    def data_formatada(self, dias=0, formato='%d%m%Y'):
        """Hoje + ``dias`` no ``formato`` do Python (padrão ddmmaaaa). Ex.: ``1`` = amanhã."""
        d = datetime.date.today() + datetime.timedelta(days=int(float(dias or 0)))
        return d.strftime(str(formato))
