package signatureswap

// builtinPrompts are the built-in mint question bank. Each tier has its own
// pool of math problems so the minted thinking text differs from anything
// the user asked; the questions are deliberately terminal-only (an integer
// final answer) and require genuine reasoning at the tier's depth.
var builtinPrompts = map[int][]string{
	1024: {
		"A train travels 60 mph for 2.5 hours, then 80 mph for 1.5 hours. What total distance does it cover? Show your working.",
		"What is the remainder when 3^100 is divided by 101? Show your reasoning.",
		"What is the sum of all prime numbers less than 50? List them first.",
		"What is the probability that a fair die thrown twice shows a sum of 7? List all favorable outcomes.",
	},
	8192: {
		"What is the greatest common divisor of 924 and 660? Use Euclid's algorithm step by step.",
		"How many positive integers less than 1000 are divisible by 7 but not by 3? Show your work.",
		"Prove that the sum of two odd integers is always even.",
		"What is the largest prime factor of 123456? Show the factorization.",
	},
	0: {
		"Compute 12345 multiplied by 6789. Show the intermediate products.",
		"How many ways are there to climb a staircase with 10 steps if you can take 1 or 2 steps at a time? Explain your recurrence.",
	},
}

// defaultMintMaxTokens is the max_tokens sent to a mint source when neither
// the source nor the tier sets one. A mint answer is a real thinking response
// and can grow well past the old tiered 800/1200/1600 budgets; this single
// ceiling replaces the tier-based ladder.
const defaultMintMaxTokens = 32000
