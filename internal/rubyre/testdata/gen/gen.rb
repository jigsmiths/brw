# Fixture generator. The expected results come from the Ruby that runs this script.
#   ruby gen.rb cases            > ../ruby_cases.jsonl
#   ruby gen.rb fuzz SEED COUNT  > ../ruby_fuzz.jsonl
require "json"
require_relative "cases"

Regexp.timeout = 2.0

# Mirrors brew's inreplace: String#gsub! / #sub! with a String replacement.
def evaluate(c)
  pat = c[:str] ? c[:p] : Regexp.new(c[:p], c[:o])
  text = c[:in].dup
  hit = c[:g] ? text.gsub!(pat, c[:r]) : text.sub!(pat, c[:r])
  { want: text, changed: !hit.nil? }
rescue Regexp::TimeoutError
  nil
rescue StandardError => e
  { err: "#{e.class}: #{e.message}" }
end

def emit(c)
  res = evaluate(c)
  return unless res
  puts JSON.generate(c.merge(res))
end

class Fuzz
  LITS = ["a", "b", "c", "A", "B", "é", "ß", "s", "S", "1", "2", "_", "-", " ", "x"].freeze
  CLASSES = ['\d', '\w', '\s', '\h', '\D', '\W', '\S', '\H', '.', '\R'].freeze
  ANCH = ['^', '$', '\A', '\z', '\Z', '\b', '\B', '\G'].freeze
  BRACKETS = ['[abc]', '[^ab]', '[a-c]', '[^a-c]', '[[:alpha:]]', '[[:^alpha:]]', '[\w&&[^a]]', '[a-z&&[^b]]', '[\d\s]', '[A-Za-z]', '[[:upper:]]', '[é-ü]', '[-a]', '[a-]', '[\]a]'].freeze
  QUANT = ["*", "+", "?", "{2}", "{1,2}", "{,2}", "{2,}", "{0,1}"].freeze
  INPUT = ["a", "b", "c", "A", "B", "é", "ß", "s", "S", "1", "2", "_", "-", " ", "\n", "x", "ab", "aa", "ss",
           "é", "\r\n", "🇯", "🇵", "‍", "👍", "क", "्", "ſ", "K", "K", "ﬁ", "fi"].freeze

  def initialize(seed)
    @r = Random.new(seed)
  end

  def pick(a) = a[@r.rand(a.size)]
  def chance(p) = @r.rand < p

  def pattern
    @groups = 0
    @names = []
    alt(3)
  end

  def alt(depth)
    n = chance(0.25) ? 2 + @r.rand(2) : 1
    Array.new(n) { seq(depth) }.join("|")
  end

  def seq(depth)
    Array.new(1 + @r.rand(4)) { item(depth) }.join
  end

  def item(depth)
    a = atom(depth)
    return a unless chance(0.4)
    a + pick(QUANT) + (chance(0.25) ? pick(["?", "+"]) : "")
  end

  def atom(depth)
    case @r.rand(100)
    when 0...30 then pick(LITS)
    when 30...40 then pick(CLASSES)
    when 40...47 then pick(ANCH)
    when 47...55 then pick(BRACKETS)
    when 55...68 then depth > 0 ? group(depth - 1) : pick(LITS)
    when 68...76 then depth > 0 ? look(depth - 1) : pick(LITS)
    when 76...80 then depth > 0 ? "(?>#{alt(depth - 1)})" : pick(LITS)
    when 80...88 then backref
    when 88...91 then pick(['(?i)', '(?m)', '(?x)', '(?i:', '(?-i)', '(?a)', '(?u)']).then { |f| f.end_with?(":") ? "#{f}#{depth > 0 ? alt(depth - 1) : 'a'})" : f }
    when 91...94 then pick(['\K', '\X', '(?~b)', '(?~ab)', '\p{Alpha}', '\p{^L}', '\p{Lu}', '\P{L}', '\p{Greek}', 'é', '\x41', '\R', '\p{Emoji}', '\p{Han}', 'ß', 'ﬁ', 'ſ', '\g<0>'])
    else pick(LITS)
    end
  end

  def group(depth)
    case @r.rand(4)
    when 0 then (@groups += 1; "(#{alt(depth)})")
    when 1 then "(?:#{alt(depth)})"
    when 2
      n = "n#{@names.size}"
      @names << n
      @groups += 1
      "(?<#{n}>#{alt(depth)})"
    else
      @groups += 1
      "(#{alt(depth)})"
    end
  end

  def fixed
    Array.new(1 + @r.rand(3)) { pick(LITS + ['.', '\d', '\w', '[ab]']) }.join
  end

  def look(depth)
    case @r.rand(6)
    when 0 then "(?=#{alt(depth)})"
    when 1 then "(?!#{alt(depth)})"
    when 2 then "(?<=#{fixed})"
    when 3 then "(?<!#{fixed})"
    when 4 then "(?<=#{fixed}|#{fixed})"
    else "(?<!#{fixed})"
    end
  end

  def backref
    return pick(LITS) if @groups.zero? && @names.empty?
    if !@names.empty? && chance(0.5)
      "\\k<#{pick(@names)}>"
    else
      "\\#{1 + @r.rand([@groups, 9].min)}"
    end
  end

  def mutate(p)
    return p unless chance(0.06)
    i = @r.rand(p.size + 1)
    p.dup.insert(i, pick(["(", ")", "[", "]", "{", "\\", "*", "?", "|", "(?", "\\k<", "{2", "-"]))
  end

  def text
    Array.new(@r.rand(11)) { pick(INPUT) }.join
  end

  REPL = ['<\0>', '[\1|\2]', '\&-', 'x', '\k<n0>', '<\`|\\\'>', ''].freeze

  def cases(count)
    count.times do
      p = mutate(pattern)
      o = pick([0, 0, 0, 1, 1, 2, 4, 5, 7, 3, 6])
      3.times do
        emit({ p: p, o: o, in: text, r: pick(REPL), g: chance(0.7), str: false })
      end
    end
  end
end

SPLIT_PATTERNS = ['', ',', '\s*', '\s+', '(,)', '(?<=a)', '(?=b)', 'x*', '\b', '(a)|(b)', '[,;]', '\d', ' ',
                  '(?:,|;)\s*', '^', '$', '\n', '(?<!a)b', 'é', 'ab*', '(\d)(\w)?', '(?<n>a)', 'a|', '\A', '\z', '(?=)']
SPLIT_TEXTS = ['', 'a,b,,c,,', 'abc', ' a  b ', '1a2b3', "x\ny\n", 'aXbxc', 'éaé', ',', 'aab', 'abab', 'a;b, c']

def split_cases
  SPLIT_PATTERNS.each do |p|
    [0, 1].each do |o|
      SPLIT_TEXTS.each do |text|
        c = { p: p, o: o, in: text }
        res = begin
          { want: text.split(Regexp.new(p, o)) }
        rescue StandardError => e
          { err: "#{e.class}: #{e.message}" }
        end
        puts JSON.generate(c.merge(res))
      end
    end
  end
end

case ARGV[0]
when "split"
  split_cases
when "cases"
  CASES.each { |c| emit(c) }
when "fuzz"
  Fuzz.new(Integer(ARGV[1])).cases(Integer(ARGV[2]))
else
  abort "usage: gen.rb cases | fuzz SEED COUNT"
end
