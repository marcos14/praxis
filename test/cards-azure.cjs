// Azure DevOps de mentira para test/cards-web.sh: responde em HTTPS as rotas de work items que
// a importação de cards usa (áreas e backlog do time, WIQL, leitura em lote) e recusa qualquer
// token que não seja o do produto de teste. Três cards no projeto Loja: 1695 (Bug, New),
// 1696 (Product Backlog Item, New) e 1697 (Product Backlog Item, Done).
const https=require('node:https');
const fs=require('node:fs');
const cards={
  1695:{'System.Title':'Total do pedido ignora o desconto','System.WorkItemType':'Bug','System.State':'New','System.TeamProject':'Loja','System.Description':'<div>O total do pedido <b>ignora o desconto</b> do cliente.</div><ul><li>Pedido com desconto de 10%</li><li>Total sai cheio</li></ul>','Microsoft.VSTS.TCM.ReproSteps':'<p>Abrir o pedido 10</p><p>Conferir o total</p>','Microsoft.VSTS.Common.AcceptanceCriteria':'<div>Total = itens - desconto.</div>'},
  1696:{'System.Title':'Exportar as vendas em CSV','System.WorkItemType':'Product Backlog Item','System.State':'New','System.TeamProject':'Loja','System.Description':'<div>O financeiro precisa baixar as vendas do período.</div>'},
  1697:{'System.Title':'Consultar o estoque por filial','System.WorkItemType':'Product Backlog Item','System.State':'Done','System.TeamProject':'Loja','System.Description':'Mostrar o saldo de cada filial.'},
};
const expected='Basic '+Buffer.from(':'+process.env.AZURE_PAT).toString('base64');
https.createServer({key:fs.readFileSync(process.env.TLS_KEY),cert:fs.readFileSync(process.env.TLS_CERT)},(req,res)=>{
  let body='';
  req.on('data',c=>body+=c);
  req.on('end',()=>{
    const path=decodeURIComponent(new URL(req.url,'https://x').pathname);
    const json=(v,status=200)=>{res.writeHead(status,{'Content-Type':'application/json'});res.end(JSON.stringify(v))};
    if(req.headers.authorization!==expected){res.writeHead(203,{'Content-Type':'text/html'});res.end('<html>Sign in</html>');return}
    if(path.endsWith('/teamsettings/teamfieldvalues'))return json({field:{referenceName:'System.AreaPath'},defaultValue:'Loja\\N3',values:[{value:'Loja\\N3',includeChildren:true}]});
    if(path.endsWith('/work/backlogconfiguration'))return json({portfolioBacklogs:[{name:'Features',workItemTypes:[{name:'Feature'}]}],requirementBacklog:{name:'Backlog items',workItemTypes:[{name:'Product Backlog Item'}]},taskBacklog:{name:'Tasks',workItemTypes:[{name:'Task'}]},bugsBehavior:'asRequirements',bugWorkItems:{workItemTypes:[{name:'Bug'}]}});
    if(path.endsWith('/wit/wiql')){
      const query=JSON.parse(body).query;
      console.log('WIQL',query);
      const ids=Object.keys(cards).map(Number).filter(id=>!query.includes("[System.State] IN ('New')")||cards[id]['System.State']==='New');
      return json({queryType:'flat',workItems:ids.map(id=>({id}))});
    }
    if(path.endsWith('/wit/workitemsbatch')){
      const ids=JSON.parse(body).ids;
      return json({value:ids.map(id=>cards[id]?{id,fields:cards[id]}:null)});
    }
    json({message:'rota inesperada: '+path},404);
  });
}).listen(8443,()=>console.log('azure de teste em 8443'));
