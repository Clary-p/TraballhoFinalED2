//não deu pra deixar tão certinho
//igual a etapa 1 dessa vez professor, desculpa :(
//ainda tem estouros, posso não conseguir resolver em tempo, mas diminuiu
//IMPORTANTE: parte dos caminhos é calculada uma única vez, durante a preparação, e outra parte é recalculada a cada turno.
//Caminhos de retorno aos hospitais são calulados de uma vez só (bloqueios não mudam de lugar então depois que a ambulância pegou o chamado
//não existe preocupação de ter que recalcular o caminho).
//a ambulância calcula o caminho a cada turno, já que ela muda de posição e um chamado que estava disponível em um turno pode expirar
//ou ser pego no próximo, e tmb a busca para quando encontra todos os destinos candidatos alcançáveis.
package main

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

type Chamado struct {
	ID    int64
	X, Y  int16
	Valor int16
	Prazo int16
	Ativo bool

	Cel       int32
	GradeProx int32
	GradeAnt  int32
	Reservado int

	ExpProx int
	ExpAnt  int

	HashProx int32
	HashAnt  int32
}

type Ambulancia struct {
	ID    int64
	X, Y  int16
	Livre bool
}

type Hospital struct {
	X, Y int16
}

const maxChamados = 1000000
const janelaPrazo = 2000
const tamCelula = 16
const valorMax = 100

var (
	leitor   *bufio.Scanner
	escritor *bufio.Writer

	hospitais []Hospital
	pool      *PoolChamados
	grade     *GradeEspacial
	tabelaIDs *TabelaIDs

	largura, altura int
	expCabecas      []int
	//- mudança etapa 2
	mapa            *Mapa     //- etapa 2: mapa com bloqueios
	buscador        *Buscador //- etapa 2: estruturas reutilizadas para BFS
)

// --- ARMAZENAMENTO DE CHAMADOS ---

// Chamados são armazenados em um array fixo (pool), referidos por índice.
// Índices de chamados removidos vão para uma pilha e são reaproveitados.
type PoolChamados struct {
	chamados []Chamado

	capacidade int
	proxIndice int // primeiro índice nunca usado
	livres     []int32
}

func NovoPool(capacidade int) *PoolChamados {
	return &PoolChamados{
		chamados:   make([]Chamado, capacidade),
		capacidade: capacidade,
		livres:     make([]int32, 0, capacidade),
	}
}

func (p *PoolChamados) Alloc() (int, bool) {
	if len(p.livres) > 0 {
		indice := int(p.livres[len(p.livres)-1])
		p.livres = p.livres[:len(p.livres)-1]
		return indice, true
	}
	if p.proxIndice >= p.capacidade {
		return 0, false
	}
	indice := p.proxIndice
	p.proxIndice++
	return indice, true
}

func (p *PoolChamados) Free(indice int) {
	if !p.chamados[indice].Ativo {
		return
	}

	p.chamados[indice] = Chamado{}
	p.livres = append(p.livres, int32(indice))
}

// --- GRADE ESPACIAL ---

type GradeEspacial struct {
	cols, linhas int
	cabecas      []int32 // primeiro chamado de cada célula, -1 se vazia
}

func NovaGrade(largura, altura int) *GradeEspacial {
	g := &GradeEspacial{
		cols:   (largura + tamCelula - 1) / tamCelula,
		linhas: (altura + tamCelula - 1) / tamCelula,
	}

	g.cabecas = make([]int32, g.cols*g.linhas)
	for i := range g.cabecas {
		g.cabecas[i] = -1
	}

	return g
}

func (g *GradeEspacial) indiceCelula(x, y int) int {
	return (y/tamCelula)*g.cols + x/tamCelula
}

func (g *GradeEspacial) Inserir(p *PoolChamados, indice int) {
	c := &p.chamados[indice]
	cel := g.indiceCelula(int(c.X), int(c.Y))

	c.Cel = int32(cel)
	c.GradeAnt = -1
	c.GradeProx = g.cabecas[cel]

	if c.GradeProx != -1 {
		p.chamados[c.GradeProx].GradeAnt = int32(indice)
	}

	g.cabecas[cel] = int32(indice)
}

// chamar antes do Free, que zera o chamado
func (g *GradeEspacial) Remover(p *PoolChamados, indice int) {
	c := &p.chamados[indice]

	if c.GradeAnt == -1 {
		g.cabecas[c.Cel] = c.GradeProx
	} else {
		p.chamados[c.GradeAnt].GradeProx = c.GradeProx
	}

	if c.GradeProx != -1 {
		p.chamados[c.GradeProx].GradeAnt = c.GradeAnt
	}

	c.GradeAnt = -1
	c.GradeProx = -1
}

// acrescenta a out os índices de chamados perto de (x, y), percorrendo celulas em anéis,
// até ter pelo menos k chamados (ou percorrer todas células).
func (g *GradeEspacial) Proximos(p *PoolChamados, x, y, k int, out []int) []int {
	cx0, cy0 := x/tamCelula, y/tamCelula
	maxR := max(g.cols, g.linhas)

	for r := 0; r <= maxR; r++ {
		for cy := cy0 - r; cy <= cy0+r; cy++ {
			if cy < 0 || cy >= g.linhas {
				continue
			}
			passo := 1
			if cy != cy0-r && cy != cy0+r {
				passo = 2 * r // r > 0 aqui, pois no anel 0 só existe uma linha
			}
			for cx := cx0 - r; cx <= cx0+r; cx += passo {
				if cx < 0 || cx >= g.cols {
					continue
				}
				for i := g.cabecas[cy*g.cols+cx]; i != -1; i = p.chamados[i].GradeProx {
					out = append(out, int(i))
				}
			}
		}
		if len(out) >= k {
			break
		}
	}
	return out
}

// --- LISTA DE EXPIRAÇÃO ---

func expInserir(p *PoolChamados, indice int) {
	c := &p.chamados[indice]
	b := c.Prazo % janelaPrazo
	c.ExpAnt = -1
	c.ExpProx = expCabecas[b]
	if c.ExpProx != -1 {
		p.chamados[c.ExpProx].ExpAnt = indice
	}
	expCabecas[b] = indice
}

func expRemover(p *PoolChamados, indice int) {
	c := &p.chamados[indice]
	if c.ExpAnt == -1 {
		expCabecas[c.Prazo%janelaPrazo] = c.ExpProx
	} else {
		p.chamados[c.ExpAnt].ExpProx = c.ExpProx
	}
	if c.ExpProx != -1 {
		p.chamados[c.ExpProx].ExpAnt = c.ExpAnt
	}
}

// -- TABELA HASH DE IDS ---

// ids com tabela hash, +fácil de localizar
type TabelaIDs struct {
	baldes []int32
}

func NovaTabelaIDs(capacidade int) *TabelaIDs {
	t := &TabelaIDs{
		baldes: make([]int32, capacidade*2+1),
	}

	for i := range t.baldes {
		t.baldes[i] = -1
	}

	return t
}

// função hash
func (t *TabelaIDs) hash(id int64) int {
	return int(uint(id) % uint(len(t.baldes)))
}

// inserção
func (t *TabelaIDs) Inserir(p *PoolChamados, indice int) {
	c := &p.chamados[indice]

	balde := t.hash(c.ID)

	c.HashAnt = -1
	c.HashProx = t.baldes[balde]

	if c.HashProx != -1 {
		p.chamados[c.HashProx].HashAnt = int32(indice)
	}

	t.baldes[balde] = int32(indice)
}

// busca por ID
func (t *TabelaIDs) Buscar(p *PoolChamados, id int64) (int, bool) {
	balde := t.hash(id)

	atual := t.baldes[balde]

	for atual != -1 {
		c := &p.chamados[atual]

		if c.Ativo && c.ID == id {
			return int(atual), true
		}

		atual = c.HashProx
	}

	return -1, false
}

// remoção
func (t *TabelaIDs) RemoverIndice(p *PoolChamados, indice int) {
	c := &p.chamados[indice]

	balde := t.hash(c.ID)

	if c.HashAnt == -1 {
		t.baldes[balde] = c.HashProx
	} else {
		p.chamados[c.HashAnt].HashProx = c.HashProx
	}

	if c.HashProx != -1 {
		p.chamados[c.HashProx].HashAnt = c.HashAnt
	}

	c.HashAnt = -1
	c.HashProx = -1
}

// lerCampos lê a próxima linha da entrada e a divide em campos.
// Devolve nil quando a entrada termina.
func lerCampos() []string {
	if !leitor.Scan() {
		return nil
	}
	return strings.Fields(leitor.Text())
}

func inteiro(s string) int {
	v, err := strconv.Atoi(s)
	if err != nil {
		panic("número inválido na entrada: " + s)
	}
	return v
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

//- mudanças etapa 2: função antiga comentada pra não perder:p
// Busca em largura q considera bloqueios.
/*
func distancia(x1, y1, x2, y2 int) int {
	return abs(x1-x2) + abs(y1-y2)
}
*/

// direcao devolve o movimento que aproxima (x, y) de (alvoX, alvoY),
// andando primeiro na horizontal.
/* 
func direcao(x, y, alvoX, alvoY int) string {
	switch {
	case x < alvoX:
		return "L"
	case x > alvoX:
		return "O"
	case y < alvoY:
		return "S"
	case y > alvoY:
		return "N"
	}
	return "P"
}
*/

// -- REPRESENTAÇÃO DO MAPA E CAMINHOS --
// Cada célula corresponde a uma posição da cidade; bloqueios incluem as bordas.
type Mapa struct {
	largura, altura int
	bloqueado       []bool
}

func NovoMapa(largura, altura int) *Mapa {
	return &Mapa{largura: largura, altura: altura, bloqueado: make([]bool, largura*altura)}
}

func (m *Mapa) indice(x, y int) int { return y*m.largura + x }

func (m *Mapa) Bloquear(x1, y1, x2, y2 int) {
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	if x1 < 0 {
		x1 = 0
	}
	if y1 < 0 {
		y1 = 0
	}
	if x2 >= m.largura {
		x2 = m.largura - 1
	}
	if y2 >= m.altura {
		y2 = m.altura - 1
	}
	for y := y1; y <= y2; y++ {
		inicio := y*m.largura + x1
		for x := x1; x <= x2; x++ {
			m.bloqueado[inicio+x-x1] = true
		}
	}
}

// - O buscador reaproveita fila e vetores entre buscas, evitando alocações por ambulância.
type Buscador struct {
	visita       []uint32
	alvo         []uint32
	dist         []int32
	primeiro     []byte
	fila         []int32
	geracao      uint32
	distHospital []int32
	dirHospital  []byte
}

func NovoBuscador(m *Mapa) *Buscador {
	n := m.largura * m.altura
	return &Buscador{visita: make([]uint32, n), alvo: make([]uint32, n), dist: make([]int32, n), primeiro: make([]byte, n), fila: make([]int32, 0, n), distHospital: make([]int32, n), dirHospital: make([]byte, n)}
}

func (b *Buscador) novaGeracao() uint32 {
	b.geracao++
	if b.geracao == 0 {
		clear(b.visita)
		clear(b.alvo)
		b.geracao = 1
	}
	return b.geracao
}

func oposta(d byte) byte {
	switch d {
	case 'L':
		return 'O'
	case 'O':
		return 'L'
	case 'S':
		return 'N'
	case 'N':
		return 'S'
	}
	return 'P'
}

// - Pré-processa busca,cada célula aponta para o hospital livre mais próximo.
func (b *Buscador) prepararHospitais(m *Mapa, hs []Hospital) {
	const infinito int32 = 1 << 30
	for i := range b.distHospital {
		b.distHospital[i] = infinito
		b.dirHospital[i] = 'P'
	}
	b.fila = b.fila[:0]
	for _, h := range hs {
		x, y := int(h.X), int(h.Y)
		if x < 0 || y < 0 || x >= m.largura || y >= m.altura {
			continue
		}
		i := m.indice(x, y)
		if m.bloqueado[i] || b.distHospital[i] == 0 {
			continue
		}
		b.distHospital[i] = 0
		b.fila = append(b.fila, int32(i))
	}
	for ini := 0; ini < len(b.fila); ini++ {
		i := int(b.fila[ini])
		x, y := i%m.largura, i/m.largura
		// A direção armazenada no vizinho aponta de volta para a célula atual.
		if x+1 < m.largura {
			b.visitarHospital(m, i, x+1, y, 'L')
		}
		if x > 0 {
			b.visitarHospital(m, i, x-1, y, 'O')
		}
		if y+1 < m.altura {
			b.visitarHospital(m, i, x, y+1, 'S')
		}
		if y > 0 {
			b.visitarHospital(m, i, x, y-1, 'N')
		}
	}
}

func (b *Buscador) visitarHospital(m *Mapa, atual, x, y int, movimento byte) {
	i := m.indice(x, y)
	if m.bloqueado[i] || b.distHospital[i] != 1<<30 {
		return
	}
	b.distHospital[i] = b.distHospital[atual] + 1
	b.dirHospital[i] = oposta(movimento)
	b.fila = append(b.fila, int32(i))
}

func (b *Buscador) movimentoAteHospital(m *Mapa, x, y int) string {
	if x < 0 || y < 0 || x >= m.largura || y >= m.altura {
		return "P"
	}
	d := b.dirHospital[m.indice(x, y)]
	if d == 0 {
		return "P"
	}
	return string(d)
}

// - Busca a menor distância da ambulância até os chamados candidatos e para assim que
// - todos os destinos alcançáveis forem encontrados. Retorna distâncias reais na grade.
func (b *Buscador) buscarCandidatos(m *Mapa, x, y int, candidatos []int, pool *PoolChamados) uint32 {
	g := b.novaGeracao()
	b.fila = b.fila[:0]
	if x < 0 || y < 0 || x >= m.largura || y >= m.altura {
		return g
	}
	origem := m.indice(x, y)
	if m.bloqueado[origem] {
		return g
	}
	pendentes := 0
	for _, ci := range candidatos {
		c := &pool.chamados[ci]
		if !c.Ativo {
			continue
		}
		tx, ty := int(c.X), int(c.Y)
		if tx < 0 || ty < 0 || tx >= m.largura || ty >= m.altura {
			continue
		}
		ti := m.indice(tx, ty)
		if b.alvo[ti] != g {
			b.alvo[ti] = g
			pendentes++
		}
	}
	b.visita[origem] = g
	b.dist[origem] = 0
	b.primeiro[origem] = 'P'
	b.fila = append(b.fila, int32(origem))
	if b.alvo[origem] == g {
		pendentes--
	}
	for ini := 0; ini < len(b.fila) && pendentes > 0; ini++ {
		i := int(b.fila[ini])
		x0, y0 := i%m.largura, i/m.largura
		// A ordem é fixa para manter resultado determinístico.
		if x0+1 < m.largura {
			b.visitar(m, i, x0+1, y0, 'L', g, &pendentes)
		}
		if x0 > 0 {
			b.visitar(m, i, x0-1, y0, 'O', g, &pendentes)
		}
		if y0+1 < m.altura {
			b.visitar(m, i, x0, y0+1, 'S', g, &pendentes)
		}
		if y0 > 0 {
			b.visitar(m, i, x0, y0-1, 'N', g, &pendentes)
		}
	}
	return g
}

func (b *Buscador) visitar(m *Mapa, atual, x, y int, mov byte, g uint32, pendentes *int) {
	i := m.indice(x, y)
	if m.bloqueado[i] || b.visita[i] == g {
		return
	}
	b.visita[i] = g
	b.dist[i] = b.dist[atual] + 1
	if atual == -1 {
		b.primeiro[i] = mov
	} else if b.dist[atual] == 0 {
		b.primeiro[i] = mov
	} else {
		b.primeiro[i] = b.primeiro[atual]
	}
	b.fila = append(b.fila, int32(i))
	if b.alvo[i] == g {
		*pendentes--
	}
}

func (b *Buscador) distanciaAte(m *Mapa, x, y int, g uint32) int {
	if x < 0 || y < 0 || x >= m.largura || y >= m.altura {
		return -1
	}
	i := m.indice(x, y)
	if b.visita[i] != g {
		return -1
	}
	return int(b.dist[i])
}
func (b *Buscador) primeiroMovimento(m *Mapa, x, y int, g uint32) string {
	if x < 0 || y < 0 || x >= m.largura || y >= m.altura {
		return "P"
	}
	i := m.indice(x, y)
	if b.visita[i] != g {
		return "P"
	}
	return string(b.primeiro[i])
}

// lerInicio lê hospitais e bloqueios informados no início.
func lerInicio() {
	c := lerCampos()
	largura = inteiro(c[1])
	altura = inteiro(c[2])
	mapa = NovoMapa(largura, altura) //- etapa 2: cria o mapa de células
	h := inteiro(lerCampos()[1])
	for i := 0; i < h; i++ {
		c := lerCampos()
		hospitais = append(hospitais, Hospital{int16(inteiro(c[0])), int16(inteiro(c[1]))})
	}
	k := inteiro(lerCampos()[1])
	for i := 0; i < k; i++ {
		lerCampos()
	} // ambulâncias iniciais
	b := inteiro(lerCampos()[1])
	for i := 0; i < b; i++ {
		c := lerCampos()
		mapa.Bloquear(inteiro(c[0]), inteiro(c[1]), inteiro(c[2]), inteiro(c[3])) //- etapa 2: registra retângulo bloqueado, inclusive bordas
	}
	lerCampos()                                 
	buscador = NovoBuscador(mapa)               
	buscador.prepararHospitais(mapa, hospitais) //- etapa 2: rotas de retorno pré-calculadas
}

func removerIndice(indice int) {
	tabelaIDs.RemoverIndice(pool, indice)
	grade.Remover(pool, indice)
	expRemover(pool, indice)
	pool.Free(indice)
}

func removerPorID(id int64) {
	indice, ok := tabelaIDs.Buscar(pool, id)
	if !ok {
		return
	}
	removerIndice(indice)
}

func removerExpirados(turno int) {
	if turno < 1 {
		return
	}
	b := (turno - 1) % janelaPrazo
	for i := expCabecas[b]; i != -1; {
		prox := pool.chamados[i].ExpProx
		if int(pool.chamados[i].Prazo) < turno {
			removerIndice(i)
		}
		i = prox
	}
}

func jogarTurno(turno int, ambulancias []Ambulancia) {
	type Par struct {
		ambIndice, chamadoIndice int
		prioridade               float64
		distancia                int
		movimento                string //- etapa 2: primeiro passo do menor caminho
	}
	movimentos := make([]string, len(ambulancias))
	usadosAmbulancias := make([]bool, len(ambulancias))
	usadosChamados := make([]bool, pool.proxIndice)
	pares := make([]Par, 0, len(ambulancias)*8)
	candidatos := make([]int, 0, 100)

	//- etapa 2: cada ambulância livre faz busca em largura na grade e usa distância de caminho,
	//- em vez da distância Manhattan da etapa 1  q ignora ruas bloqueadas.
	for ai, a := range ambulancias {
		if !a.Livre {
			continue
		}
		candidatos = grade.Proximos(pool, int(a.X), int(a.Y), 8, candidatos[:0])
		g := buscador.buscarCandidatos(mapa, int(a.X), int(a.Y), candidatos, pool)
		for _, ci := range candidatos {
			c := &pool.chamados[ci]
			if !c.Ativo {
				continue
			}
			dist := buscador.distanciaAte(mapa, int(c.X), int(c.Y), g)
			if dist < 0 || int(c.Prazo) < turno+dist {
				continue
			}
			mov := buscador.primeiroMovimento(mapa, int(c.X), int(c.Y), g)
			prioridade := float64(c.Valor) / float64(dist+1)
			pares = append(pares, Par{ambIndice: ai, chamadoIndice: ci, prioridade: prioridade, distancia: dist, movimento: mov})
		}
	}

	sort.Slice(pares, func(i, j int) bool {
		if pares[i].prioridade == pares[j].prioridade {
			return pares[i].distancia < pares[j].distancia
		}
		return pares[i].prioridade > pares[j].prioridade
	})
	for _, p := range pares {
		if usadosAmbulancias[p.ambIndice] || usadosChamados[p.chamadoIndice] {
			continue
		}
		movimentos[p.ambIndice] = p.movimento //- etapa 2: movimento do caminho BFS
		usadosAmbulancias[p.ambIndice] = true
		usadosChamados[p.chamadoIndice] = true
	}

	//- ambulâncias ocupadas seguem a direção PRÉ-CALCULADA ao hospital livre mais próximo.
	for ai, a := range ambulancias {
		if !a.Livre {
			movimentos[ai] = buscador.movimentoAteHospital(mapa, int(a.X), int(a.Y))
		}
		if movimentos[ai] == "" {
			movimentos[ai] = "P"
		}
	}
	for ai, a := range ambulancias {
		fmt.Fprintln(escritor, a.ID, movimentos[ai])
	}
	fmt.Fprintln(escritor, "FIM")
	escritor.Flush()
}

func main() {
	leitor = bufio.NewScanner(os.Stdin)
	leitor.Buffer(make([]byte, 1<<16), 1<<20)
	escritor = bufio.NewWriter(os.Stdout)

	lerInicio()
	pool = NovoPool(maxChamados)
	grade = NovaGrade(largura, altura)
	expCabecas = make([]int, janelaPrazo)
	for i := range expCabecas {
		expCabecas[i] = -1
	}
	tabelaIDs = NovaTabelaIDs(maxChamados)

	fmt.Fprintln(escritor, "PRONTO")
	escritor.Flush()

	for {
		c := lerCampos() // TURNO t
		if c == nil {
			return // fim da partida
		}
		turno := inteiro(c[1])

		n := inteiro(lerCampos()[1]) // CHAMADOS n
		for i := 0; i < n; i++ {
			c := lerCampos()

			indice, ok := pool.Alloc()
			if !ok {
				continue // pool cheio
			}
			pool.chamados[indice] = Chamado{
				ID:       int64(inteiro(c[0])),
				X:        int16(inteiro(c[1])),
				Y:        int16(inteiro(c[2])),
				Valor:    int16(inteiro(c[3])),
				Prazo:    int16(inteiro(c[4])),
				Ativo:    true,
				HashProx: -1,
				HashAnt:  -1,
			}

			grade.Inserir(pool, indice)
			expInserir(pool, indice)
			tabelaIDs.Inserir(pool, indice)
		}

		r := inteiro(lerCampos()[1]) // RECOLHIDOS r
		for i := 0; i < r; i++ {
			removerPorID(int64(inteiro(lerCampos()[0])))
		}
		removerExpirados(turno)

		k := inteiro(lerCampos()[1]) // AMBULANCIAS k
		ambulancias := make([]Ambulancia, k)
		for i := 0; i < k; i++ {
			c := lerCampos()
			ambulancias[i] = Ambulancia{int64(inteiro(c[0])), int16(inteiro(c[1])), int16(inteiro(c[2])), c[3] == "LIVRE"}
		}

		e := inteiro(lerCampos()[1]) // PLACAR e
		for i := 0; i < e; i++ {
			lerCampos()
		}
		lerCampos() // FIM

		jogarTurno(turno, ambulancias)
	}
}
