# -*- coding: utf-8 -*-
"""Tests of the parts of the core that do not need a Windows desktop: .dfm reading, the
locator over simulated windows, dialog text, key formats and the evidence summary.

    python -m unittest discover -s deploy/robo/tests -v

Runs with any Python 3.10+; robot (Robot Framework) is needed only for the summary test.
"""
import json
import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from uirobot import dfm, paths, summary  # noqa: E402
from uirobot.dialogs import parse_copied, same_button  # noqa: E402
from uirobot.drivers.vcl import VclDriver, choose, map_controls  # noqa: E402
from uirobot.win32 import Rect, tc_keys  # noqa: E402

FORM = """object FormCliente: TFormCliente
  Left = 0
  Top = 0
  Caption = 'Cadastro de Clientes'
  PixelsPerInch = 96
  object PageControl1: TPageControl
    Left = 0
    Top = 0
    Width = 600
    Height = 300
    object TabDados: TTabSheet
      Caption = '&Dados'
      object LabelNome: TLabel
        Left = 8
        Top = 8
        Width = 40
        Height = 15
        Caption = 'Nome *'
        FocusControl = EditNome
      end
      object LabelCidade: TLabel
        Left = 8
        Top = 44
        Width = 50
        Height = 15
        Caption = 'Cidade:'
      end
      object EditNome: TEdit
        Left = 8
        Top = 26
        Width = 200
        Height = 23
        TabOrder = 0
      end
      object EditCidade: TEdit
        Left = 64
        Top = 40
        Width = 200
        Height = 23
        TabOrder = 1
      end
      object EditCodigo: TEdit
        Left = 300
        Top = 26
        Width = 80
        Height = 23
        Enabled = False
        DataField = 'CD_CLIENTE'
      end
      object ListClientes: TListView
        Left = 8
        Top = 80
        Width = 400
        Height = 150
        Columns = <
          item
            Caption = 'Nome'
          end>
        ViewStyle = vsReport
      end
      object ButtonSalvar: TButton
        Left = 8
        Top = 240
        Width = 90
        Height = 25
        Caption = '&Salvar'
      end
      object ButtonExcluir: TButton
        Left = 104
        Top = 240
        Width = 90
        Height = 25
        Caption = 'E&xcluir'
      end
      object SpeedAjuda: TSpeedButton
        Left = 500
        Top = 8
        Width = 23
        Height = 22
        Caption = '?'
      end
    end
    object TabSobre: TTabSheet
      Caption = 'Sobre'
      object EditVersao: TEdit
        Left = 8
        Top = 8
        Width = 100
        Height = 23
      end
    end
  end
  object Panel1: TPanel
    Left = 0
    Top = 300
    object TGroupBox
      Left = 0
      Top = 0
    end
  end
end
"""


class FakeWin:
    """Simulated windows: handle -> class, text, parent, client position, visible, enabled."""

    def __init__(self):
        self.w = {}

    def add(self, h, cls, parent=0, text='', x=0, y=0, visible=True, enabled=True):
        self.w[h] = dict(cls=cls, parent=parent, text=text, x=x, y=y, visible=visible, enabled=enabled)
        return h

    def dpi(self, h): return 96
    def class_name(self, h): return self.w[h]['cls']
    def text(self, h): return self.w[h]['text']
    def parent(self, h): return self.w[h]['parent']
    def visible(self, h): return self.w[h]['visible']
    def enabled(self, h): return self.w[h]['enabled']
    def exists(self, h): return h in self.w

    def descendants(self, h):
        out = []
        for c in self.children(h):
            out += [c] + self.descendants(c)
        return out

    def children(self, h):
        return [k for k, v in self.w.items() if v['parent'] == h]

    def is_descendant(self, a, h):
        while h:
            if h == a:
                return True
            h = self.w[h]['parent'] if h in self.w else 0
        return False

    def rect(self, h):   # screen position = client position inside the parent (all parents at 0, 0)
        return Rect(self.w[h]['x'], self.w[h]['y'], self.w[h]['x'] + 10, self.w[h]['y'] + 10)

    def to_client(self, parent, x, y): return x, y
    def process_windows(self, pid, only_visible=True): return [h for h, v in self.w.items() if v['parent'] == 0]


def screen(win):
    """The form as Windows shows it: VCL windows with class names; labels are not windows."""
    win.add(1, 'TFormCliente', text='Cadastro de Clientes')
    win.add(2, 'TPageControl', 1)
    win.add(3, 'TTabSheet', 2, '&Dados')
    win.add(4, 'TTabSheet', 2, 'Sobre', visible=False)
    win.add(10, 'TEdit', 3, 'Maria', 8, 26)
    win.add(11, 'TEdit', 3, '', 64, 40)
    win.add(12, 'TEdit', 3, '42', 300, 26, enabled=False)
    win.add(13, 'TListView', 3, '', 8, 80)
    win.add(14, 'TButton', 3, '&Salvar', 8, 240)
    win.add(15, 'TButton', 3, 'E&xcluir', 104, 240)
    win.add(20, 'TEdit', 4, '1.0', 8, 8, visible=False)
    win.add(30, 'TPanel', 1)
    win.add(31, 'TGroupBox', 30)
    return win


class DfmTest(unittest.TestCase):
    def test_parse(self):
        root, pixels = dfm.parse(FORM)
        self.assertEqual((root.name, root.cls, root.caption, pixels), ('FormCliente', 'TFormCliente', 'Cadastro de Clientes', 96))
        names = [o.name for o in dfm.walk(root)]
        self.assertIn('ListClientes', names)
        self.assertIn('EditVersao', names)
        group = [o for o in dfm.walk(root) if o.cls == 'TGroupBox'][0]
        self.assertEqual(group.parent.name, 'Panel1')   # unnamed objects keep the tree aligned
        code = [o for o in dfm.walk(root) if o.name == 'EditCodigo'][0]
        self.assertEqual((code.data_field, code.flags['Enabled'], code.path()), ('CD_CLIENTE', 'False', 'PageControl1/TabDados/EditCodigo'))

    def test_decode_string(self):
        self.assertEqual(dfm.decode_string("'T'#237'tulo *'"), 'Título *')
        self.assertEqual(dfm.decode_string("'D''Ávila'"), "D'Ávila")

    def test_labels(self):
        root, _ = dfm.parse(FORM)
        by = {o.name: o for o in dfm.walk(root)}
        self.assertEqual(dfm.label_for(by['EditNome']), 'Nome')       # FocusControl, without the * marker
        self.assertEqual(dfm.label_for(by['EditCidade']), 'Cidade')   # label on the left, same line
        self.assertEqual(dfm.clean_caption('&Salvar <F6>'), 'Salvar')

    def test_index(self):
        with tempfile.TemporaryDirectory() as d:
            os.makedirs(os.path.join(d, 'src'))
            os.makedirs(os.path.join(d, '__history'))
            with open(os.path.join(d, 'src', 'Cliente.dfm'), 'w', encoding='latin-1') as f:
                f.write(FORM)
            with open(os.path.join(d, '__history', 'Velho.dfm'), 'w') as f:
                f.write('object X: TVelho\nend\n')
            index = dfm.DfmIndex(d)
            self.assertTrue(index.path_of('TFormCliente').endswith('Cliente.dfm'))
            self.assertEqual(index.path_of('TVelho'), '')
            self.assertIsNotNone(index.for_class('tformcliente'))
            self.assertIsNone(index.for_class('TOutra'))


class PathTest(unittest.TestCase):
    def test_split(self):
        self.assertEqual(paths.split_path('PageControl1/TabDados/EditNome'), ['PageControl1', 'TabDados', 'EditNome'])
        self.assertEqual(paths.split_path('Frame.Button'), ['Frame', 'Button'])
        self.assertEqual(paths.split_path('Versão 1.0'), ['Versão 1.0'])
        self.assertEqual(paths.split_path('Processo(App)/Window(#32770, "A/B", 1)'), ['Processo(App)', 'Window(#32770, "A/B", 1)'])
        self.assertFalse(paths.is_path('Nome do cliente'))
        self.assertTrue(paths.is_path('Window(TButton, OK)'))
        self.assertEqual(paths.func_args('TButton, "&Sim", 2'), ['TButton', '&Sim', '2'])
        self.assertTrue(paths.match_text('Exemplo*', 'Exemplo do robô'))


class LocatorTest(unittest.TestCase):
    def setUp(self):
        self.win = screen(FakeWin())
        self.root, _ = dfm.parse(FORM)
        self.driver = VclDriver('', win=self.win)
        self.driver.dfm_of = lambda h: (self.root, 96) if self.win.class_name(h) == 'TFormCliente' else None

    def test_map(self):
        mapped = {c.handle: c for c in map_controls(self.win, 1, self.root)}
        self.assertEqual(mapped[10].name, 'EditNome')
        self.assertEqual(mapped[10].label, 'Nome')
        self.assertEqual(mapped[11].name, 'EditCidade')
        self.assertEqual(mapped[12].data_field, 'CD_CLIENTE')
        self.assertEqual(mapped[13].name, 'ListClientes')   # the only TListView on both sides
        self.assertEqual(mapped[14].label, '')               # buttons have their own caption
        self.assertEqual(mapped[20].name, 'EditVersao')
        self.assertEqual(mapped[4].name, 'TabSobre')
        self.assertEqual(mapped[13].path, 'PageControl1/TabDados/ListClientes')

    def test_map_when_the_form_shrinks(self):
        # The form did not fit the screen: the panel aligned to the right is 9 px to the left
        # of its design position, and the fields inside it are still found by name.
        root, _ = dfm.parse("""object FormEntrada: TFormEntrada
  ClientWidth = 1273
  PixelsPerInch = 96
  object PainelVisual: TPanel
    Left = 0
    Top = 0
    Align = alClient
  end
  object PainelEntrada: TPanel
    Left = 873
    Top = 0
    Align = alRight
    object EditUsuario: TEdit
      Left = 21
      Top = 260
    end
    object EditSenha: TEdit
      Left = 21
      Top = 316
    end
  end
end
""")
        win = FakeWin()
        win.add(1, 'TFormEntrada')
        win.add(2, 'TPanel', 1, x=864)
        win.add(3, 'TPanel', 1)
        win.add(4, 'TEdit', 2, x=21, y=260)
        win.add(5, 'TEdit', 2, x=21, y=316)
        mapped = {c.handle: c.name for c in map_controls(win, 1, root)}
        self.assertEqual(mapped, {2: 'PainelEntrada', 3: 'PainelVisual', 4: 'EditUsuario', 5: 'EditSenha'})
        # Two windows out of place are not guessed.
        win.w[3]['x'] = 50
        mapped = {c.handle: c.name for c in map_controls(win, 1, root)}
        self.assertEqual((mapped[2], mapped[3], mapped[4]), ('', '', ''))

    def find(self, key):
        el = self.driver.find(1, key)
        return el.target if el else None

    def test_find(self):
        self.assertEqual(self.find('EditNome'), 10)           # component name
        self.assertEqual(self.find('Nome'), 10)               # label
        self.assertEqual(self.find('cidade'), 11)             # label, any case
        self.assertEqual(self.find('CD_CLIENTE'), 12)         # data field
        self.assertEqual(self.find('Salvar'), 14)             # caption without &
        self.assertEqual(self.find('Excluir'), 15)
        self.assertEqual(self.find('PageControl1/TabDados/EditCidade'), 11)
        self.assertEqual(self.find('PageControl1.TabSobre.EditVersao'), 20)
        self.assertEqual(self.find('Window(TPageControl)/Window(TTabSheet, Sobre)/Window(TEdit, *, 1)'), 20)
        self.assertIsNone(self.find('Inexistente'))
        speed = self.find('SpeedAjuda')                         # not a window: placed by the .dfm
        self.assertEqual((speed.kind, speed.parent, speed.x, speed.y), ('graphic', 3, 500, 8))

    def test_process_path(self):
        self.win.add(50, '#32770', text='Confirmação')
        self.win.add(51, 'Button', 50, '&Sim')
        self.win.add(52, 'Button', 50, '&Não')
        el = self.driver.find(1, 'Processo(App)/Window(#32770, Confirma*)/Window(Button, &Não)', lambda name: 99)
        self.assertEqual(el.target, 52)
        self.assertEqual(choose(self.win, [51, 52], 'Button', '&Não', 2), 52)
        self.assertTrue(self.driver.screen_matches(1, 'FormCliente'))
        self.assertTrue(self.driver.screen_matches(1, 'TFormCliente'))
        self.assertTrue(self.driver.screen_matches(1, 'Cadastro*'))

    def test_without_sources(self):
        self.driver.dfm_of = lambda h: None
        self.assertEqual(self.find('Salvar'), 14)             # caption still works
        self.assertIsNone(self.find('EditNome'))


class DialogTest(unittest.TestCase):
    def test_copied_message_box(self):
        txt = '---------------------------\r\nConfirmação\r\n---------------------------\r\nExcluir o cliente "Ana"?\r\n---------------------------\r\nSim   Não   \r\n---------------------------\r\n'
        self.assertEqual(parse_copied(txt), 'Excluir o cliente "Ana"?')

    def test_copied_task_dialog(self):
        txt = '[Window Title]\nLivros\n\n[Content]\nExcluir o livro "X", de Y?\n\n[Yes] [No]\n'
        self.assertEqual(parse_copied(txt), 'Excluir o livro "X", de Y?')

    def test_buttons(self):
        self.assertTrue(same_button('Sim', '&Yes'))
        self.assertTrue(same_button('não', '&No'))
        self.assertTrue(same_button('Cancelar', 'Cancel'))
        self.assertFalse(same_button('Sim', '&No'))


class KeysTest(unittest.TestCase):
    def test_testcomplete(self):
        self.assertEqual(tc_keys('123[Enter]'), '123{ENTER}')
        self.assertEqual(tc_keys('^a[BS]'), '^a{BACKSPACE}')
        self.assertEqual(tc_keys('![Tab]'), '+{TAB}')
        self.assertEqual(tc_keys('a+b'), 'a{+}b')
        self.assertEqual(tc_keys('[F5]'), '{F5}')


class SummaryTest(unittest.TestCase):
    def test_build(self):
        with tempfile.TemporaryDirectory() as d:
            with open(os.path.join(d, 'prints.jsonl'), 'w', encoding='utf-8') as f:
                f.write(json.dumps({'suite': 'S', 'caso': 'B', 'arquivo': 'prints/002_B_FALHA.png'}) + '\n')
            open(os.path.join(d, 'log.html'), 'w').close()
            cases = [{'suite': 'S', 'caso': 'A', 'situacao': 'aprovado', 'mensagem': ''},
                     {'suite': 'S', 'caso': 'B', 'situacao': 'reprovado', 'mensagem': 'texto errado'}]
            s = summary.build(d, 1, cases, summary.read_prints(d), 3.21)
            self.assertEqual((s['situacao'], s['casos']['aprovados'], s['casos']['falhas'], s['relatorio']), ('reprovado', 1, 1, 'log.html'))
            text = summary.write(d, s)
            self.assertIn('REPROVADO - 2 caso(s): 1 aprovado(s), 1 com falha', text)
            self.assertIn('print: prints/002_B_FALHA.png', text)
            self.assertTrue(os.path.exists(os.path.join(d, 'resumo.json')))
            self.assertEqual(summary.build(d, 252, [], [], 0)['situacao'], 'erro')


class WaivedTest(unittest.TestCase):
    def test_names_and_match(self):
        from uirobot import waived
        self.assertEqual(waived.names({'PRAXIS_WAIVED_CASES': 'Salva cliente\nCadastro>Exclui cliente\n\n'}), ['Salva cliente', 'Cadastro>Exclui cliente'])
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, 'waived.txt')
            with open(path, 'w', encoding='utf-8', newline='') as f:
                f.write('Emite nota (ICMS)\r\n')
            self.assertEqual(waived.names({'PRAXIS_WAIVED_CASES_FILE': path}), ['Emite nota (ICMS)'])
        self.assertEqual(waived.names({'PRAXIS_WAIVED_CASES_FILE': 'nao-existe.txt'}), [])
        names = ['Salva cliente', 'Cadastro>Exclui cliente']
        self.assertTrue(waived.waived('Pedidos', 'salva  cliente', names))
        self.assertTrue(waived.waived('Cadastro', 'Exclui cliente', names))
        self.assertFalse(waived.waived('Pedidos', 'Exclui cliente', names))
        self.assertFalse(waived.waived('Pedidos', 'Salva cliente novo', names))


if __name__ == '__main__':
    unittest.main()
