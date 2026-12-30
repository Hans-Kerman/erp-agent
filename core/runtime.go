// Package core 提供最小 Agent Runtime。
package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// State 表示一次 Run 的生命周期状态。
type State string

const (
	StateReady     State = "ready"
	StateThinking  State = "thinking"
	StateExecuting State = "executing"
	StateWaiting   State = "waiting"
	StateDone      State = "done"
	StateFailed    State = "failed"
	StateCanceled  State = "canceled"
)

// ActionKind 表示模型本轮交给 Runtime 的动作。
type ActionKind string

const (
	ActionAnswer   ActionKind = "answer"
	ActionCallTool ActionKind = "call_tool"
	ActionAskUser  ActionKind = "ask_user"
)

// Role 表示历史消息的来源。
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message 是传给模型的最小上下文单元。
type Message struct {
	Role    Role
	Content string
}

// ToolCall 是模型请求的一次工具调用。
type ToolCall struct {
	Name      string
	Arguments json.RawMessage
}

// Action 是模型返回的一个动作。首版每轮只接受一个动作。
type Action struct {
	Kind     ActionKind
	Text     string
	Question string
	Call     ToolCall
}

// Answer 创建一个直接回答动作。
func Answer(text string) Action {
	return Action{Kind: ActionAnswer, Text: text}
}

// CallTool 创建一个工具调用动作。
func CallTool(name string, arguments json.RawMessage) Action {
	return Action{
		Kind: ActionCallTool,
		Call: ToolCall{Name: name, Arguments: arguments},
	}
}

// AskUser 创建一个询问用户动作。
func AskUser(question string) Action {
	return Action{Kind: ActionAskUser, Question: question}
}

// Model 根据当前历史决定下一步动作。
type Model interface {
	Next(ctx context.Context, history []Message) (Action, error)
}

// OutcomeKind 表示工具执行结果。
type OutcomeKind string

const (
	OutcomeCompleted OutcomeKind = "completed"
	OutcomeAskUser   OutcomeKind = "ask_user"
	OutcomeFailed    OutcomeKind = "failed"
)

// ToolOutcome 是工具返回给 Runtime 的结果。
type ToolOutcome struct {
	Kind     OutcomeKind
	Value    string
	Question string
	Err      error
}

// Completed 创建成功的工具结果。
func Completed(value string) ToolOutcome {
	return ToolOutcome{Kind: OutcomeCompleted, Value: value}
}

// ToolAskUser 创建要求用户输入的工具结果。
func ToolAskUser(question string) ToolOutcome {
	return ToolOutcome{Kind: OutcomeAskUser, Question: question}
}

// ToolFailed 创建失败的工具结果。
func ToolFailed(err error) ToolOutcome {
	return ToolOutcome{Kind: OutcomeFailed, Err: err}
}

// Tool 是 Runtime 可以调用的最小工具接口。
// userInput 为 nil 时表示首次调用；非 nil 时表示用户回复了工具的问题。
type Tool interface {
	Name() string
	Invoke(ctx context.Context, call ToolCall, userInput *string) ToolOutcome
}

var (
	ErrInvalidAction  = errors.New("core: invalid model action")
	ErrMaxSteps       = errors.New("core: maximum steps exceeded")
	ErrUnknownTool    = errors.New("core: unknown tool")
	ErrRunNotWaiting  = errors.New("core: run is not waiting for user input")
	ErrEmptyQuestion  = errors.New("core: empty user question")
	ErrEmptyToolError = errors.New("core: tool returned failure without an error")
)

// Runtime 驱动模型、工具和用户之间的最小控制流。
type Runtime struct {
	model    Model
	tools    map[string]Tool
	maxSteps int
}

// New 创建 Runtime。
func New(model Model, tools []Tool, maxSteps int) (*Runtime, error) {
	if model == nil {
		return nil, errors.New("core: model is nil")
	}
	if maxSteps <= 0 {
		return nil, errors.New("core: max steps must be positive")
	}

	registered := make(map[string]Tool, len(tools))
	for _, tool := range tools {
		if tool == nil {
			return nil, errors.New("core: tool is nil")
		}
		name := tool.Name()
		if name == "" {
			return nil, errors.New("core: tool name is empty")
		}
		if _, exists := registered[name]; exists {
			return nil, fmt.Errorf("core: duplicate tool %q", name)
		}
		registered[name] = tool
	}

	return &Runtime{model: model, tools: registered, maxSteps: maxSteps}, nil
}

// Start 从用户消息创建并推进一次 Run。
func (rt *Runtime) Start(ctx context.Context, message string) (*Run, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	run := &Run{
		runtime: rt,
		state:   StateReady,
		history: []Message{{Role: RoleUser, Content: message}},
	}
	run.state = StateThinking
	return run, run.advance(ctx)
}

type pendingOwner string

const (
	pendingModel pendingOwner = "model"
	pendingTool  pendingOwner = "tool"
)

type pendingRequest struct {
	owner    pendingOwner
	question string
	call     ToolCall
	tool     Tool
}

// Run 是一次可暂停、恢复或取消的 Agent 执行。
// 首版假设一个 Run 由一个调用方串行驱动，不提供并发安全保证。
type Run struct {
	runtime *Runtime
	state   State

	history []Message
	pending pendingRequest
	answer  string
	err     error
	steps   int
}

// State 返回当前状态。
func (r *Run) State() State { return r.state }

// Answer 返回最终回答；Run 未完成时为空。
func (r *Run) Answer() string { return r.answer }

// Question 返回 Waiting 状态下需要展示给用户的问题。
func (r *Run) Question() string {
	if r.state != StateWaiting {
		return ""
	}
	return r.pending.question
}

// Err 返回失败或取消原因。
func (r *Run) Err() error { return r.err }

// Steps 返回已经调用模型的次数。
func (r *Run) Steps() int { return r.steps }

// History 返回历史消息的副本。
func (r *Run) History() []Message {
	return append([]Message(nil), r.history...)
}

// Reply 将用户回复交给当前等待者，并继续推进 Run。
func (r *Run) Reply(ctx context.Context, input string) error {
	if r.state != StateWaiting {
		return ErrRunNotWaiting
	}
	if ctx == nil {
		ctx = context.Background()
	}

	pending := r.pending
	r.pending = pendingRequest{}
	r.history = append(r.history, Message{Role: RoleUser, Content: input})

	if pending.owner == pendingModel {
		r.state = StateThinking
		return r.advance(ctx)
	}

	r.state = StateExecuting
	outcome := pending.tool.Invoke(ctx, pending.call, &input)
	if err := r.handleToolOutcome(pending.call, pending.tool, outcome); err != nil {
		return err
	}
	if r.state != StateThinking {
		return nil
	}
	return r.advance(ctx)
}

// Cancel 取消当前 Run。已结束的 Run 不会被改变。
func (r *Run) Cancel() {
	if r.state == StateDone || r.state == StateFailed || r.state == StateCanceled {
		return
	}
	r.pending = pendingRequest{}
	r.state = StateCanceled
	r.err = context.Canceled
}

func (r *Run) advance(ctx context.Context) error {
	for r.state == StateThinking {
		if err := ctx.Err(); err != nil {
			return r.stopForContext(err)
		}
		if r.steps >= r.runtime.maxSteps {
			return r.fail(ErrMaxSteps)
		}

		r.steps++
		action, err := r.runtime.model.Next(ctx, r.History())
		if err != nil {
			return r.fail(err)
		}

		switch action.Kind {
		case ActionAnswer:
			r.history = append(r.history, Message{Role: RoleAssistant, Content: action.Text})
			r.answer = action.Text
			r.state = StateDone

		case ActionAskUser:
			if action.Question == "" {
				return r.fail(ErrEmptyQuestion)
			}
			r.history = append(r.history, Message{Role: RoleAssistant, Content: action.Question})
			r.pending = pendingRequest{
				owner:    pendingModel,
				question: action.Question,
			}
			r.state = StateWaiting

		case ActionCallTool:
			if action.Call.Name == "" {
				return r.fail(ErrInvalidAction)
			}
			tool, ok := r.runtime.tools[action.Call.Name]
			if !ok {
				return r.fail(fmt.Errorf("%w: %s", ErrUnknownTool, action.Call.Name))
			}
			r.history = append(r.history, Message{
				Role:    RoleAssistant,
				Content: "调用工具: " + action.Call.Name,
			})
			r.state = StateExecuting
			outcome := tool.Invoke(ctx, action.Call, nil)
			if err := r.handleToolOutcome(action.Call, tool, outcome); err != nil {
				return err
			}

		default:
			return r.fail(fmt.Errorf("%w: unknown action kind %q", ErrInvalidAction, action.Kind))
		}
	}
	return nil
}

func (r *Run) handleToolOutcome(call ToolCall, tool Tool, outcome ToolOutcome) error {
	switch outcome.Kind {
	case OutcomeCompleted:
		r.history = append(r.history, Message{Role: RoleTool, Content: outcome.Value})
		r.state = StateThinking
		return nil

	case OutcomeAskUser:
		if outcome.Question == "" {
			return r.fail(ErrEmptyQuestion)
		}
		r.pending = pendingRequest{
			owner:    pendingTool,
			question: outcome.Question,
			call:     call,
			tool:     tool,
		}
		r.state = StateWaiting
		return nil

	case OutcomeFailed:
		if outcome.Err == nil {
			return r.fail(ErrEmptyToolError)
		}
		return r.fail(outcome.Err)

	default:
		return r.fail(fmt.Errorf("%w: unknown tool outcome %q", ErrInvalidAction, outcome.Kind))
	}
}

func (r *Run) stopForContext(err error) error {
	if errors.Is(err, context.Canceled) {
		r.state = StateCanceled
		r.err = err
		return err
	}
	return r.fail(err)
}

func (r *Run) fail(err error) error {
	r.state = StateFailed
	r.err = err
	r.pending = pendingRequest{}
	return err
}
