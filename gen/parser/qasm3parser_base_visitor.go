// Code generated from qasm3Parser.g4 by ANTLR 4.13.2. DO NOT EDIT.

package parser // qasm3Parser
import "github.com/antlr4-go/antlr/v4"

type Baseqasm3ParserVisitor struct {
	*antlr.BaseParseTreeVisitor
}

func (v *Baseqasm3ParserVisitor) VisitProgram(ctx *ProgramContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitVersion(ctx *VersionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitStatement(ctx *StatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitAnnotation(ctx *AnnotationContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitScope(ctx *ScopeContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitPragma(ctx *PragmaContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitStatementOrScope(ctx *StatementOrScopeContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitCalibrationGrammarStatement(ctx *CalibrationGrammarStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitIncludeStatement(ctx *IncludeStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitBreakStatement(ctx *BreakStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitContinueStatement(ctx *ContinueStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitEndStatement(ctx *EndStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitForStatement(ctx *ForStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitIfStatement(ctx *IfStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitReturnStatement(ctx *ReturnStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitWhileStatement(ctx *WhileStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitSwitchStatement(ctx *SwitchStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitSwitchCaseItem(ctx *SwitchCaseItemContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitBarrierStatement(ctx *BarrierStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitBoxStatement(ctx *BoxStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDelayStatement(ctx *DelayStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitNopStatement(ctx *NopStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitGateCallStatement(ctx *GateCallStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitMeasureArrowAssignmentStatement(ctx *MeasureArrowAssignmentStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitResetStatement(ctx *ResetStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitAliasDeclarationStatement(ctx *AliasDeclarationStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitClassicalDeclarationStatement(ctx *ClassicalDeclarationStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitConstDeclarationStatement(ctx *ConstDeclarationStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitIoDeclarationStatement(ctx *IoDeclarationStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitOldStyleDeclarationStatement(ctx *OldStyleDeclarationStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitQuantumDeclarationStatement(ctx *QuantumDeclarationStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDefStatement(ctx *DefStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitExternStatement(ctx *ExternStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitGateStatement(ctx *GateStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitAssignmentStatement(ctx *AssignmentStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitExpressionStatement(ctx *ExpressionStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitCalStatement(ctx *CalStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDefcalStatement(ctx *DefcalStatementContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitBitwiseXorExpression(ctx *BitwiseXorExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitAdditiveExpression(ctx *AdditiveExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDurationofExpression(ctx *DurationofExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitParenthesisExpression(ctx *ParenthesisExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitComparisonExpression(ctx *ComparisonExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitMultiplicativeExpression(ctx *MultiplicativeExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitLogicalOrExpression(ctx *LogicalOrExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitCastExpression(ctx *CastExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitPowerExpression(ctx *PowerExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitBitwiseOrExpression(ctx *BitwiseOrExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitCallExpression(ctx *CallExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitBitshiftExpression(ctx *BitshiftExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitBitwiseAndExpression(ctx *BitwiseAndExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitEqualityExpression(ctx *EqualityExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitLogicalAndExpression(ctx *LogicalAndExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitIndexExpression(ctx *IndexExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitUnaryExpression(ctx *UnaryExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitLiteralExpression(ctx *LiteralExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitAliasExpression(ctx *AliasExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDeclarationExpression(ctx *DeclarationExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitMeasureExpression(ctx *MeasureExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitQuantumCallExpression(ctx *QuantumCallExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitRangeExpression(ctx *RangeExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitSetExpression(ctx *SetExpressionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitArrayLiteral(ctx *ArrayLiteralContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitIndexOperator(ctx *IndexOperatorContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitIndexedIdentifier(ctx *IndexedIdentifierContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitReturnSignature(ctx *ReturnSignatureContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitGateModifier(ctx *GateModifierContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitScalarType(ctx *ScalarTypeContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitQubitType(ctx *QubitTypeContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitArrayType(ctx *ArrayTypeContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitArrayReferenceType(ctx *ArrayReferenceTypeContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDesignator(ctx *DesignatorContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDefcalTarget(ctx *DefcalTargetContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDefcalArgumentDefinition(ctx *DefcalArgumentDefinitionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDefcalOperand(ctx *DefcalOperandContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitGateOperand(ctx *GateOperandContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitExternArgument(ctx *ExternArgumentContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitArgumentDefinition(ctx *ArgumentDefinitionContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitArgumentDefinitionList(ctx *ArgumentDefinitionListContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDefcalArgumentDefinitionList(ctx *DefcalArgumentDefinitionListContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitDefcalOperandList(ctx *DefcalOperandListContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitExpressionList(ctx *ExpressionListContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitIdentifierList(ctx *IdentifierListContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitGateOperandList(ctx *GateOperandListContext) interface{} {
	return v.VisitChildren(ctx)
}

func (v *Baseqasm3ParserVisitor) VisitExternArgumentList(ctx *ExternArgumentListContext) interface{} {
	return v.VisitChildren(ctx)
}
