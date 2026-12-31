# Pesquisa — holders de ciclo (E5), PT-BR

**Status:** rascunho, **precisa de revisão do product owner** (a leitura do texto em português). O texto da porta falsa (§3) e o consentimento **não devem ser usados fora do time** antes de a assessoria jurídica responder (L9 e L13). Tradução de `survey.md` como ele está depois da #976: mesmos IDs, mesma ordem de opções, sem benefício, número ou retorno acrescentado. As respostas entram na mesma contagem das em inglês (`scripts/product/survey_tally.py`).

**Onde as respostas ficam:** respostas, contatos deixados em F1 e toda exportação ficam somente em `data/product/interviews/` (gitignored, nunca versionado). Este arquivo é público: sem nomes e sem valores.

## 1. Perguntas

Q1 a Q8 perguntam sobre algo que já aconteceu. Q4 é a única pergunta de texto livre antes da porta falsa.

**Bloco de preço (Q9 a Q12).** Mostre antes de Q9, como está, em tela ou linha própria: *Isto é pesquisa, nada está à venda e nenhum preço é uma oferta.*
Cada uma recebe um valor mensal digitado (um número, sem símbolo de moeda) ou "não sei dizer".

| ID | Pergunta | Resposta |
|---|---|---|
| Q1 | Da última vez que você tentou ganhar algo com moedas que tem, o que usou? | "earn" / poupança da corretora · dual investment · opções vendidas por conta própria · empréstimo · staking · vault de DeFi · outro · nunca tentei (pule para a Q6) |
| Q2 | Quando você usou isso pela última vez? | no último mês · há 1–6 meses · há 6–24 meses · há mais tempo |
| Q3 | Você parou de usar? | não, ainda uso · sim, parei · sim, e passei para outra coisa |
| Q4 | O que aconteceu para você parar, ou quase parar? | texto livre, opcional |
| Q5 | Como você checou se valia a pena? | o rendimento que o produto mostrava · comparei com simplesmente manter · minha própria planilha · não verifiquei · outro |
| Q6 | Você já deu a um aplicativo, um bot, um produto de corretora ou outra pessoa permissão para operar em uma de suas contas? | sim, e ainda dou · sim, e retirei · não |
| Q7 | Você já viu uma ferramenta ou uma pessoa fazer algo na sua conta que você não esperava? | sim · não · nunca dei acesso a ninguém |
| Q8 | No último ano, pelo que você pagou para gerir ou ganhar com suas moedas? (todas que se aplicam) | taxas ou parte do rendimento · assinatura de uma ferramenta · um curso ou grupo · sinais · nada |
| Q9 | Pensando em uma ferramenta que vende opções das suas moedas para renda mensal: a partir de que preço mensal ela parece tão barata que você duvida da qualidade? | um valor mensal digitado · não sei dizer |
| Q10 | A que preço mensal essa ferramenta parece uma pechincha? | um valor mensal digitado · não sei dizer |
| Q11 | A partir de que preço mensal ela começa a parecer cara, embora você ainda pudesse considerá-la? | um valor mensal digitado · não sei dizer |
| Q12 | A que preço mensal ela é cara demais para considerar? | um valor mensal digitado · não sei dizer |

## 2. Nota (N1)

O Net Promoter Score padrão, sobre o produto citado em Q1; pulado quando Q1 = nunca tentei.

> N1. Qual a chance de você recomendar a um amigo o produto que usou mais recentemente (sua resposta em Q1)? 0 = nenhuma chance, 10 = com certeza recomendaria.

## 3. Porta falsa (parte D, sempre por último)

Mostre o texto como está, sem acrescentar nada: sem benefícios, números ou retornos. **Rascunho, não usar fora do time antes da assessoria jurídica (L9).**

> Estamos explorando um serviço que venderia opções das suas moedas para buscar renda mensal. Ele enviaria ordens na sua própria conta da corretora por uma chave de API que pode operar, mas não pode sacar, então suas moedas nunca saem da sua corretora. Ele mostraria o motivo de cada operação e o pior caso antes de assumir um risco, e começaria com um teste gratuito no ambiente de testes da corretora, sem dinheiro de verdade. Pode perder dinheiro. Ainda não existe nada.

- **F1.** Há uma lista de espera para o teste. Você quer entrar agora? — *sim, me inclua (deixe um e-mail)* · *não* · *agora não*
- **F2.** O que fez você decidir isso? — texto livre, opcional

Cada resposta tem exatamente um resultado: **Joined** (sim e e-mail), **Declined** (não), **Undecided** (agora não, ou sim sem e-mail).
