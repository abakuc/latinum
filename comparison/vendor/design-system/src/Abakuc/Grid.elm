module Abakuc.Grid exposing (Filter, Grid, Row, emptyFilter, view)

import Dict
import Html exposing (..)
import Html.Attributes exposing (..)
import Html.Events exposing (onClick, onInput)


type alias Row =
    { key : String, day : String, cells : List String, status : String, search : String }


type alias Grid =
    { name : String, action : String, headings : List String, dated : Bool, rows : List Row }


type alias Filter =
    { query : String, from : String, until : String, status : String, size : Int, page : Int }


emptyFilter =
    Filter "" "" "" "" 5 1


choice chosen opt =
    option [ value opt, selected (chosen == opt) ] [ text opt ]


visible filter row =
    (filter.status == "" || row.status == filter.status)
        && (filter.from == "" || row.day >= filter.from)
        && (filter.until == "" || row.day <= filter.until)
        && String.contains (String.toLower (String.trim filter.query)) (String.toLower row.search)


view config m g =
    let
        s =
            m.snapshot

        f =
            Maybe.withDefault emptyFilter (Dict.get g.name m.filters)

        change edit =
            config.change g.name (edit >> (\filter -> { filter | page = 1 }))

        count =
            String.fromInt

        reversed =
            f.from /= "" && f.until /= "" && f.from > f.until

        rows =
            List.filter (visible f) g.rows

        total =
            List.length rows

        pages =
            Basics.max 1 ((total + f.size - 1) // f.size)

        current =
            clamp 1 pages f.page

        offset =
            (current - 1) * f.size

        move caption delta blocked =
            button [ disabled blocked, onClick (config.change g.name (\latest -> { latest | page = current + delta })) ] [ text caption ]

        field caption kind currentValue setter =
            label [] [ text caption, input [ type_ kind, value currentValue, onInput (setter >> change) ] [] ]

        dates =
            if g.dated then
                [ field "From (UTC)" "date" f.from (\x latest -> { latest | from = x })
                , field "Through (UTC)" "date" f.until (\x latest -> { latest | until = x })
                , label []
                    [ text "Date range"
                    , select
                        [ onInput
                            (\x ->
                                change
                                    (\latest ->
                                        { latest
                                            | from = x
                                            , until =
                                                if x == "" then
                                                    ""

                                                else
                                                    s.today
                                        }
                                    )
                            )
                        ]
                        (option [ value "", selected (f.from == "" && f.until == "") ] [ text "All dates" ]
                            :: option [ disabled True, selected ((f.from /= "" || f.until /= "") && (not (List.member f.from [ s.today, s.week, s.month ]) || f.until /= s.today)) ] [ text "Custom" ]
                            :: List.map (\( k, v ) -> option [ value k, selected (f.from == k && f.until == s.today) ] [ text v ])
                                [ ( s.today, "Today" ), ( s.week, "Last 7 days" ), ( s.month, "Last 30 days" ) ]
                        )
                    ]
                ]

            else
                []

        statuses =
            List.foldl
                (\r xs ->
                    if r.status == "" || List.member r.status xs then
                        xs

                    else
                        r.status :: xs
                )
                []
                g.rows

        statusChoices =
            if List.isEmpty statuses && f.status == "" then
                []

            else
                [ label []
                    [ text "Status"
                    , select [ onInput (\x -> change (\latest -> { latest | status = x })) ]
                        (option [ value "", selected (f.status == "") ] [ text "All statuses" ]
                            :: List.map (choice f.status)
                                (if f.status /= "" && not (List.member f.status statuses) then
                                    f.status :: statuses

                                 else
                                    statuses
                                )
                        )
                    ]
                ]

        cell row i content =
            td [ classList [ ( "numeric", List.member (List.head (List.drop i g.headings) |> Maybe.withDefault "") config.numeric ) ] ]
                [ if i == 0 && g.action /= "" && row.key /= "" then
                    button [ class "row-link", onClick (config.invoke g.action row.key) ] [ strong [] [ text content ] ]

                  else if row.status /= "" && row.status == content then
                    span [ classList [ ( "pill", True ), ( "pending", config.pending content ) ] ] [ text content ]

                  else
                    text content
                ]

        rowView row =
            tr [] (List.indexedMap (cell row) row.cells)
    in
    div [ class "grid-block", attribute "data-grid" g.name ]
        [ div [ class "tools" ]
            ([ field "Search" "search" f.query (\x latest -> { latest | query = x }) ]
                ++ dates
                ++ statusChoices
                ++ [ button [ onClick (change (\latest -> { emptyFilter | size = latest.size })) ] [ text "Clear" ] ]
            )
        , if reversed then
            p [ attribute "role" "alert" ] [ text "The start date must be on or before the end date." ]

          else
            text ""
        , div [ class "grid-scroll", tabindex 0, attribute "role" "region", attribute "aria-label" g.name ]
            [ table [ attribute "aria-label" g.name ]
                [ thead [] [ tr [] (List.map (\h -> th [ attribute "scope" "col" ] [ text h ]) g.headings) ]
                , tbody [] (List.map rowView (List.take f.size (List.drop offset rows)))
                ]
            ]
        , if total == 0 then
            p [ class "empty" ] [ text "No matching records" ]

          else
            text ""
        , div [ class "paging" ]
            [ label [] [ text "Rows", select [ onInput (\x -> change (\latest -> { latest | size = Maybe.withDefault 5 (String.toInt x) })) ] (List.map (choice (count f.size)) [ "5", "10", "25", "50" ]) ]
            , span [ attribute "aria-live" "polite" ]
                [ text
                    (count total
                        ++ (if total == 1 then
                                " record"

                            else
                                " records"
                           )
                    )
                ]
            , move "Prev" -1 (current <= 1)
            , span [] [ text ("Page " ++ count current ++ " of " ++ count pages) ]
            , move "Next" 1 (current >= pages)
            ]
        ]
