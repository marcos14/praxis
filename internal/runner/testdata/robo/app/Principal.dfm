object FormPrincipal: TFormPrincipal
  Left = 0
  Top = 0
  Caption = 'Exemplo do rob'#244
  ClientHeight = 400
  ClientWidth = 576
  Color = clBtnFace
  Font.Charset = DEFAULT_CHARSET
  Font.Color = clWindowText
  Font.Height = -12
  Font.Name = 'Segoe UI'
  Font.Style = []
  Position = poScreenCenter
  OnCreate = FormCreate
  TextHeight = 15
  object PageControl1: TPageControl
    Left = 8
    Top = 8
    Width = 560
    Height = 384
    ActivePage = TabCadastro
    TabOrder = 0
    object TabCadastro: TTabSheet
      Caption = 'Cadastro'
      object LabelNome: TLabel
        Left = 8
        Top = 12
        Width = 33
        Height = 15
        Caption = 'Nome'
        FocusControl = EditNome
      end
      object LabelCidade: TLabel
        Left = 272
        Top = 12
        Width = 37
        Height = 15
        Caption = 'Cidade'
      end
      object EditNome: TEdit
        Left = 8
        Top = 30
        Width = 250
        Height = 23
        TabOrder = 0
      end
      object EditCidade: TEdit
        Left = 272
        Top = 30
        Width = 250
        Height = 23
        TabOrder = 1
      end
      object CheckAtivo: TCheckBox
        Left = 8
        Top = 62
        Width = 97
        Height = 17
        Caption = 'Ativo'
        Checked = True
        State = cbChecked
        TabOrder = 2
      end
      object ButtonIncluir: TButton
        Left = 8
        Top = 88
        Width = 90
        Height = 25
        Caption = '&Incluir'
        TabOrder = 3
        OnClick = ButtonIncluirClick
      end
      object ButtonExcluir: TButton
        Left = 104
        Top = 88
        Width = 90
        Height = 25
        Caption = '&Excluir'
        Enabled = False
        TabOrder = 4
        OnClick = ButtonExcluirClick
      end
      object ButtonLimpar: TButton
        Left = 200
        Top = 88
        Width = 90
        Height = 25
        Caption = '&Limpar'
        TabOrder = 5
        OnClick = ButtonLimparClick
      end
      object ListClientes: TListView
        Left = 8
        Top = 122
        Width = 536
        Height = 220
        Columns = <
          item
            Caption = 'Nome'
            Width = 200
          end
          item
            Caption = 'Cidade'
            Width = 200
          end
          item
            Caption = 'Ativo'
            Width = 80
          end>
        HideSelection = False
        ReadOnly = True
        RowSelect = True
        TabOrder = 6
        ViewStyle = vsReport
        OnSelectItem = ListClientesSelectItem
      end
    end
    object TabSobre: TTabSheet
      Caption = 'Sobre'
      ImageIndex = 1
      object LabelVersao: TLabel
        Left = 8
        Top = 12
        Width = 60
        Height = 15
        Caption = 'Vers'#227'o 1.0'
      end
      object LabelCodigo: TLabel
        Left = 8
        Top = 40
        Width = 39
        Height = 15
        Caption = 'C'#243'digo'
        FocusControl = EditCodigo
      end
      object EditCodigo: TEdit
        Left = 8
        Top = 58
        Width = 100
        Height = 23
        Enabled = False
        TabOrder = 0
        Text = '42'
      end
    end
  end
end
