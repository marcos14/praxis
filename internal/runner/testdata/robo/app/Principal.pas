unit Principal;

interface

uses
  Winapi.Windows, System.SysUtils, System.Classes, System.UITypes, Vcl.Controls, Vcl.Forms,
  Vcl.StdCtrls, Vcl.ComCtrls, Vcl.Dialogs;

type
  TFormPrincipal = class(TForm)
    PageControl1: TPageControl;
    TabCadastro: TTabSheet;
    TabSobre: TTabSheet;
    LabelNome: TLabel;
    LabelCidade: TLabel;
    EditNome: TEdit;
    EditCidade: TEdit;
    CheckAtivo: TCheckBox;
    ButtonIncluir: TButton;
    ButtonExcluir: TButton;
    ButtonLimpar: TButton;
    ListClientes: TListView;
    LabelVersao: TLabel;
    LabelCodigo: TLabel;
    EditCodigo: TEdit;
    procedure FormCreate(Sender: TObject);
    procedure ButtonIncluirClick(Sender: TObject);
    procedure ButtonExcluirClick(Sender: TObject);
    procedure ButtonLimparClick(Sender: TObject);
    procedure ListClientesSelectItem(Sender: TObject; Item: TListItem; Selected: Boolean);
  private
    procedure Atualizar;
  end;

var
  FormPrincipal: TFormPrincipal;

implementation

{$R *.dfm}

procedure TFormPrincipal.FormCreate(Sender: TObject);
begin
  Atualizar;
end;

procedure TFormPrincipal.Atualizar;
begin
  Caption := Format('Exemplo do rob'#$F4' - %d cliente(s)', [ListClientes.Items.Count]);
  ButtonExcluir.Enabled := ListClientes.Selected <> nil;
end;

procedure TFormPrincipal.ButtonIncluirClick(Sender: TObject);
var
  Item: TListItem;
begin
  if Trim(EditNome.Text) = '' then
  begin
    Application.MessageBox('Informe o nome do cliente.', 'Aviso', MB_OK or MB_ICONWARNING);
    Exit;
  end;
  Item := ListClientes.Items.Add;
  Item.Caption := Trim(EditNome.Text);
  Item.SubItems.Add(Trim(EditCidade.Text));
  if CheckAtivo.Checked then
    Item.SubItems.Add('Sim')
  else
    Item.SubItems.Add('N'#$E3'o');
  EditNome.Clear;
  EditCidade.Clear;
  Atualizar;
end;

procedure TFormPrincipal.ButtonExcluirClick(Sender: TObject);
var
  Item: TListItem;
begin
  Item := ListClientes.Selected;
  if Item = nil then
    Exit;
  if Application.MessageBox(PChar(Format('Excluir o cliente "%s"?', [Item.Caption])),
    'Confirma'#$E7#$E3'o', MB_YESNO or MB_ICONQUESTION) = IDYES then
  begin
    Item.Delete;
    Atualizar;
  end;
end;

procedure TFormPrincipal.ButtonLimparClick(Sender: TObject);
begin
  // Delphi's own message form (not a Windows message box): the robot reads it through Ctrl+C.
  if MessageDlg('Limpar todos os clientes?', mtConfirmation, [mbYes, mbNo], 0) = mrYes then
  begin
    ListClientes.Items.Clear;
    Atualizar;
  end;
end;

procedure TFormPrincipal.ListClientesSelectItem(Sender: TObject; Item: TListItem; Selected: Boolean);
begin
  Atualizar;
end;

end.
