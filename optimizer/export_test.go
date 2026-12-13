package optimizer

var (
	OptimizeWith       = optimize
	FoldConstants      = foldConstants
	PropagateConstants = propagateConstants
	SimplifyBranches   = simplifyBranches
	SimplifyModifiers  = simplifyModifiers
	RemoveIdentities   = removeIdentities
	CancelInverses     = cancelInverses
	MergeRotations     = mergeRotations
)
