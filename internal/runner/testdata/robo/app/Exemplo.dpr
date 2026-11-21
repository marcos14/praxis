program Exemplo;

{ Minimal VCL program used as a fixture by the real test of the interface robot
  (TestWindowsVMRobo): fields, buttons, a list, tabs and confirmation messages. }

uses
  Vcl.Forms,
  Principal in 'Principal.pas' {FormPrincipal};

begin
  Application.Initialize;
  Application.MainFormOnTaskbar := True;
  Application.Title := 'Exemplo do rob'#$F4;
  Application.CreateForm(TFormPrincipal, FormPrincipal);
  Application.Run;
end.
