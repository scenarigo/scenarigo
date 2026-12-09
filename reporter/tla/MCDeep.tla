------------------------------ MODULE MCDeep -------------------------------
(* A retry policy over two children: root -> p, b; p (policy) -> t (its     *)
(* attempt); t -> c1, c2.                                                   *)
EXTENDS Slots

MCNodes == {"root", "p", "t", "c1", "c2", "b"}
MCParent == [n \in MCNodes |->
               CASE n = "root" -> None
                 [] n \in {"p", "b"} -> "root"
                 [] n = "t" -> "p"
                 [] OTHER -> "t"]
MCKids == [n \in MCNodes |->
             CASE n = "root" -> <<"p", "b">>
               [] n = "p" -> <<"t">>
               [] n = "t" -> <<"c1", "c2">>
               [] OTHER -> <<>>]
MCPolicy == {"p"}
MCAttempt == {"t"}
=============================================================================
