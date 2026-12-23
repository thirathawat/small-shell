package syntax

// Program is a list of statements that run one after another.
type Program []Statement

// Statement is a list of pipelines joined by && and ||. Its first pipeline always runs.
type Statement struct {
	Pipelines []Pipeline
	// Background is set if the statement ends with &. It then has one pipeline.
	Background bool
}

// Condition says when a pipeline runs, given the one that ran before it.
type Condition int

const (
	// Always is the condition of the first pipeline in a statement.
	Always Condition = iota
	// OnSuccess runs a pipeline after && if the exit status is 0.
	OnSuccess
	// OnFailure runs a pipeline after || if the exit status is not 0.
	OnFailure
)

// Pipeline is one or more commands, each reading the output of the one before it.
type Pipeline struct {
	Condition Condition
	Commands  []Command
	// Text is the source of the commands.
	Text string
}

// Command is a simple command. At least one of its fields has an element.
type Command struct {
	Assignments  []Assignment
	Args         []Word
	Redirections []Redirection
}

// Assignment gives a variable a value.
type Assignment struct {
	Name  string
	Value Word
}

// RedirectionOperator says what a redirection does.
type RedirectionOperator int

const (
	// Input reads from the file at Path.
	Input RedirectionOperator = iota
	// Truncate replaces the content of the file at Path.
	Truncate
	// Append adds to the end of the file at Path.
	Append
	// Duplicate writes to where the descriptor Source writes.
	Duplicate
)

// Redirection changes what one of a command's file descriptors refers to.
type Redirection struct {
	Descriptor int
	Operator   RedirectionOperator
	// Path is set unless the operator is Duplicate.
	Path Word
	// Source is set only if the operator is Duplicate.
	Source int
}

// Word is text that expansion turns into the arguments of a command.
type Word struct {
	Parts []Part
	// IsAssignment is set for an argument of export in the form NAME=value. Like the value of an
	// Assignment, it always expands to one argument.
	IsAssignment bool
}

// PartKind says what a part of a word stands for.
type PartKind int

const (
	// Text stands for itself.
	Text PartKind = iota
	// Variable stands for the value of the variable that Text names.
	Variable
	// Status stands for the exit status of the last pipeline.
	Status
	// Home stands for the home directory. It is always quoted.
	Home
)

// Part is a piece of a word. In a quoted part, spaces and wildcards have no special meaning.
type Part struct {
	Kind   PartKind
	Text   string
	Quoted bool
}
